package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"sync"
	"time"
)

type healthLease struct {
	Claimed, Progress                                bool
	Run, Mode, Family, Protocol, CatalogVersion, Set string
	IDs                                              []string
	Expires                                          int64
}
type healthCheckpoint struct {
	Run string
	Row HealthMeasurement
}

type remoteHealth struct {
	lease    healthLease
	progress bool
	contact  int64
	pending  *HealthRun
	assembly healthAssembly
}
type agentHealthControl struct {
	mu    sync.Mutex
	peers map[string]int64
	jobs  map[string]*remoteHealth
}

func healthSet(catalog string, targets []HealthTarget) string {
	a := append([]HealthTarget(nil), targets...)
	sort.Slice(a, func(i, j int) bool { return a[i].ID < a[j].ID })
	h := sha256.New()
	h.Write([]byte(catalog))
	enc := json.NewEncoder(h)
	for _, t := range a {
		_ = enc.Encode(t)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (s *server) healthAgentAPI(w http.ResponseWriter, r *http.Request) {
	node, e := url.PathUnescape(r.Header.Get("X-Node"))
	key := s.cfg.Agents[node]
	if s.health.ctx == nil || e != nil || key == "" || subtle.ConstantTimeCompare([]byte("Bearer "+key), []byte(r.Header.Get("Authorization"))) != 1 {
		w.WriteHeader(401)
		return
	}
	var in struct {
		Version    int
		Claim      string
		Chunk      *HealthChunk
		Progress   bool
		Checkpoint *healthCheckpoint
	}
	if decode(http.MaxBytesReader(w, r.Body, 16384), &in) != nil || in.Version != healthWireVersion {
		w.WriteHeader(400)
		return
	}
	c := &s.agentHealth
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now().Unix()
	if c.peers == nil {
		c.peers = map[string]int64{}
	}
	c.peers[node] = now
	job := c.jobs[node]
	if job != nil {
		job.contact = now
	}
	if in.Checkpoint != nil {
		if in.Claim != "" || in.Chunk != nil || job == nil || job.pending != nil || !job.progress || !job.lease.Claimed || job.lease.Expires <= now || in.Checkpoint.Run != job.lease.Run {
			w.WriteHeader(409)
			return
		}
		s.persistHealthCheckpoint(w, node, job, in.Checkpoint.Row)
		return
	}
	if in.Claim != "" {
		if in.Chunk != nil || job == nil || job.lease.Run != in.Claim || job.lease.Expires <= now || job.lease.Claimed {
			w.WriteHeader(409)
			return
		}
		job.lease.Claimed = true
		job.progress = in.Progress
		w.WriteHeader(204)
		return
	}
	if in.Chunk == nil {
		if job == nil || job.lease.Expires <= now || job.assembly.complete || job.pending != nil {
			w.WriteHeader(204)
			return
		}
		lease := job.lease
		lease.Progress = in.Progress
		jsonOut(w, lease)
		return
	}
	if job == nil || job.lease.Expires <= now || !job.lease.Claimed || job.pending != nil {
		w.WriteHeader(409)
		return
	}
	next := job.assembly
	if next.parts != nil {
		next.parts = make(map[int][]byte, len(job.assembly.parts))
		for k, v := range job.assembly.parts {
			next.parts[k] = v
		}
	}
	body, e := next.push(*in.Chunk)
	if e != nil {
		w.WriteHeader(400)
		return
	}
	if body == nil {
		job.assembly = next
		w.WriteHeader(204)
		return
	}
	var rows []HealthMeasurement
	if decode(bytes.NewReader(body), &rows) != nil || len(rows) > len(job.lease.IDs) {
		w.WriteHeader(400)
		return
	}
	existing, e := findHealth(s.db, node, job.lease.Run, false)
	if e != nil || existing.State != "running" {
		w.WriteHeader(409)
		return
	}
	approved := map[string]HealthTarget{}
	targets, e := s.healthTargets(job.lease.Mode, job.lease.Family, job.lease.Protocol, func() []string {
		if job.lease.Mode == "custom" {
			return job.lease.IDs
		}
		return nil
	}())
	if e != nil {
		w.WriteHeader(409)
		return
	}
	for _, t := range targets {
		approved[t.ID] = t
	}
	// Keep only locally approved labels and enumerated results, not agent-provided
	// freeform strings or any address/certificate data.
	existing.State = "running"
	prior := existing.Results
	existing.Results = nil
	for _, m := range rows {
		t, ok := approved[m.ID]
		if !ok || m.Planned != 0 || len(m.Attempts) > healthAttempts {
			w.WriteHeader(400)
			return
		}
		delete(approved, m.ID)
		for _, a := range m.Attempts {
			if a.MS != nil && (a.Failure != "" || *a.MS < 0 || *a.MS > 2500) {
				w.WriteHeader(400)
				return
			}
			if a.MS == nil {
				switch a.Failure {
				case "refused", "timeout", "cancelled", "permission", "unavailable", "unapproved":
				default:
					w.WriteHeader(400)
					return
				}
			}
		}
		timedOut := m.Status == "timeout" && !healthMeasurementFinished(m)
		m.Province, m.Carrier, m.Protocol, m.Family = t.Province, t.Carrier, t.Protocol, t.Family
		summarizeHealth(&m)
		if timedOut {
			m.Status = "timeout"
			existing.State = "timeout"
		}

		for _, old := range prior {
			if old.ID == m.ID && !healthAttemptPrefix(old.Attempts, m.Attempts) {
				w.WriteHeader(409)
				return
			}
		}
		existing.Results = append(existing.Results, m)
	}
	for _, old := range prior {
		if _, missing := approved[old.ID]; missing {
			existing.Results = append(existing.Results, old)
		}
	}
	settleHealthRun(&existing)
	existing.Ended = now
	existing.Stats = summarizeHealthRun(existing)
	if e = updateHealth(s.db, node, existing); e != nil {
		// The fully verified terminal snapshot can be retried by the hub
		// without accepting further result writes or dispatching another lease.
		job.pending = &existing
		w.WriteHeader(503)
		return
	}
	job.assembly = next
	w.WriteHeader(204)
}

func (s *server) remoteHealthAPI(w http.ResponseWriter, r *http.Request, node string) {
	c := &s.agentHealth
	c.mu.Lock()
	defer c.mu.Unlock()
	job := c.jobs[node]
	now := time.Now().Unix()
	if r.Method == http.MethodGet {
		if r.URL.Query().Get("summary") == "1" {
			if job != nil && job.pending != nil {
				v := summarizeHealthRun(*job.pending)
				v.State = "storage-pending"
				jsonOut(w, v)
				return
			}
			summary, e := healthSummary(s.db, node)
			if e != nil {
				w.WriteHeader(500)
				return
			}
			jsonOut(w, summary)
			return
		}

		if r.URL.Query().Get("catalog") == "1" {
			var list []HealthTarget
			if cat := s.cfg.HealthCatalog; cat != nil && now-c.peers[node] <= 30 {
				for _, t := range cat.Targets {
					list = append(list, HealthTarget{ID: t.ID, Alias: t.Alias, Province: t.Province, Carrier: t.Carrier, Protocol: t.Protocol, Family: t.Family})
				}
			}
			jsonOut(w, map[string]any{"Regions": healthRegions, "Carriers": healthCarriers, "Targets": list, "Remote": true, "Ready": now-c.peers[node] <= 30})
			return
		}
		list, e := listHealth(s.db, node)
		if e != nil {
			w.WriteHeader(500)
			return
		}
		if job != nil && job.pending != nil {
			for i := range list {
				if list[i].ID == job.pending.ID {
					list[i] = *job.pending
					list[i].State = "storage-pending"
				}
			}
		}
		jsonOut(w, list)
		return
	}
	var in struct {
		Action, ID, Mode, Family, Protocol, Token, Routes, Batch, RetryOf string
		Targets, Bandwidth                                                []string
		External, AcceptBandwidth                                         bool
	}
	if decode(http.MaxBytesReader(w, r.Body, healthRequestBytes), &in) != nil {
		http.Error(w, "invalid health request or byte budget exceeded", http.StatusBadRequest)
		return
	}
	switch in.Action {
	case "cancel":
		if job == nil || job.lease.Run != in.ID || job.assembly.complete || job.pending != nil {
			w.WriteHeader(404)
			return
		}
		existing, e := findHealth(s.db, node, in.ID, false)
		if e != nil {
			w.WriteHeader(500)
			return
		}
		existing.State = "cancelled"
		existing.Ended = now
		settleHealthRun(&existing)
		if e = updateHealth(s.db, node, existing); e != nil {
			job.pending = &existing
			w.WriteHeader(202)
			return
		}
		delete(c.jobs, node)
		w.WriteHeader(204)
		return
	case "delete":
		if job != nil && job.lease.Run == in.ID && !job.assembly.complete {
			w.WriteHeader(409)
			return
		}
		if _, e := s.db.Exec("DELETE FROM health_runs WHERE node=? AND id=?", node, in.ID); e != nil {
			w.WriteHeader(500)
			return
		}
		w.WriteHeader(204)
		return
	case "start":
	default:
		w.WriteHeader(400)
		return
	}
	if in.RetryOf != "" {
		http.Error(w, "remote health retry is not supported", http.StatusNotImplemented)
		return
	}
	if !healthToken.MatchString(in.Token) || in.Batch != "" && !healthToken.MatchString(in.Batch) || in.Mode == "common" || in.External || len(in.Bandwidth) > 0 || (in.Routes != "" && in.Routes != "skip") || s.cfg.HealthCatalog == nil {
		w.WriteHeader(400)
		return
	}
	if now-c.peers[node] > 30 {
		w.WriteHeader(409)
		return
	}
	if old, e := findHealth(s.db, node, in.Token, true); e == nil {
		jsonOut(w, old)
		return
	}
	if job != nil && !job.assembly.complete {
		w.WriteHeader(409)
		return
	}
	var last int64
	if e := s.db.QueryRow("SELECT coalesce(max(stamp),0) FROM health_cooldown WHERE node=?", node).Scan(&last); e != nil {
		w.WriteHeader(500)
		return
	}
	if now-last < 300 {
		w.WriteHeader(429)
		return
	}
	targets, e := s.healthTargets(in.Mode, in.Family, in.Protocol, in.Targets)
	if e != nil || len(targets) == 0 {
		w.WriteHeader(400)
		return
	}
	report := HealthRun{ID: randomID(), Batch: in.Batch, Mode: in.Mode, State: "running", Family: in.Family, Protocol: in.Protocol, Started: now, Configured: len(targets), CatalogVersion: s.cfg.HealthCatalog.Version, Results: []HealthMeasurement{}}
	report.TargetSet = sum(s.admin + "health/" + healthSet(report.CatalogVersion, targets))
	setHealthSelection(&report, targets, targets)
	report.Stats = summarizeHealthRun(report)
	ids := make([]string, 0, len(targets))
	for _, t := range targets {
		ids = append(ids, t.ID)
	}
	if c.jobs == nil {
		c.jobs = map[string]*remoteHealth{}
	}
	lease := healthLease{Run: report.ID, Mode: in.Mode, Family: in.Family, Protocol: in.Protocol, CatalogVersion: report.CatalogVersion, Set: healthSet(report.CatalogVersion, targets), IDs: ids, Expires: now + 330}
	encoded, err := json.Marshal(lease)
	if err != nil || len(encoded)+1 > healthLeaseBytes {
		http.Error(w, "health task byte budget exceeded", http.StatusRequestEntityTooLarge)
		return
	}
	if e := insertHealth(s.db, node, in.Token, report); e != nil {
		w.WriteHeader(500)
		return
	}
	c.jobs[node] = &remoteHealth{lease: lease, assembly: healthAssembly{run: report.ID}}
	jsonOut(w, report)
}

func agentHealthLoop(ctx context.Context, c Config, worker *routeWorker) {
	client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	agentHealthLoopWith(ctx, c, worker, client, newHealthBatch(), 5*time.Second)
}

func agentHealthLoopWith(ctx context.Context, c Config, worker *routeWorker, client *http.Client, runner healthBatch, poll time.Duration) {
	if c.HealthCatalog == nil || !c.EnableHealthAgent {
		return
	}
	base, e := url.Parse(c.Endpoint)
	if e != nil || base.Scheme != "https" || base.Path != "/api/report" {
		return
	}
	base.Path = "/api/health-agent"

	exchange := func(run context.Context, claim string, chunk *HealthChunk, checkpoint *healthCheckpoint) (*healthLease, error) {
		payload, _ := json.Marshal(struct {
			Version    int
			Claim      string
			Chunk      *HealthChunk
			Progress   bool              `json:",omitempty"`
			Checkpoint *healthCheckpoint `json:",omitempty"`
		}{healthWireVersion, claim, chunk, true, checkpoint})
		r, e := http.NewRequestWithContext(run, "POST", base.String(), bytes.NewReader(payload))
		if e != nil {
			return nil, e
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Node", url.PathEscape(c.Name))
		r.Header.Set("Authorization", "Bearer "+c.Token)
		resp, e := client.Do(r)
		if e != nil {
			return nil, e
		}
		defer resp.Body.Close()
		if resp.StatusCode == 204 {
			return nil, nil
		}
		if resp.StatusCode != 200 || chunk != nil {
			return nil, errors.New("health protocol rejected")
		}
		var lease healthLease
		encoded, e := io.ReadAll(io.LimitReader(resp.Body, healthLeaseBytes+1))
		if e != nil || len(encoded) > healthLeaseBytes || decode(bytes.NewReader(encoded), &lease) != nil {
			return nil, errors.New("invalid health lease or byte budget exceeded")
		}
		return &lease, nil
	}
	tick := time.NewTicker(poll)
	defer tick.Stop()
	var previous string
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		job, e := exchange(ctx, "", nil, nil)
		now := time.Now().Unix()
		if e != nil || job == nil || job.Claimed || job.Run == previous || !healthToken.MatchString(job.Run) || job.Expires <= now || job.Expires > now+330 || job.CatalogVersion != c.HealthCatalog.Version {
			continue
		}
		ids := job.IDs
		if job.Mode == "national" {
			ids = nil
		}
		targets, e := c.HealthCatalog.selectTargets(job.Mode, job.Family, job.Protocol, ids)
		if e != nil || len(targets) != len(job.IDs) || healthSet(c.HealthCatalog.Version, targets) != job.Set || worker.running.Load() || len(c.Returns) > 0 && time.Until(nextRoute(time.Now())) <= 5*time.Minute || !worker.diagnostic.TryLock() {
			continue
		}
		func() {
			defer worker.diagnostic.Unlock()
			if _, e := exchange(ctx, job.Run, nil, nil); e != nil {
				return
			}
			run, stop := context.WithDeadline(ctx, time.Unix(job.Expires, 0))
			defer stop()
			// Cancellation is polled over the authenticated outbound transport.
			done := make(chan struct{})
			defer close(done)
			go func() {
				check := time.NewTicker(4 * time.Second)
				defer check.Stop()
				for {
					select {
					case <-done:
						return
					case <-run.Done():
						return
					case <-check.C:
						v, e := exchange(run, "", nil, nil)
						if e == nil && (v == nil || v.Run != job.Run) {
							stop()
							return
						}
					}
				}
			}()
			var lk sync.Mutex
			result := map[string]HealthMeasurement{}
			measure, finishMeasure := context.WithTimeout(run, 5*time.Minute)
			// Discard unacknowledged checkpoint backlog on a slow link;
			// the bounded terminal chunks still contain all measured rows.
			checkpointCtx, stopCheckpoint := context.WithCancel(run)
			defer stopCheckpoint()
			dirty := make(chan HealthMeasurement, 16)
			flushed := make(chan struct{})
			go func() {
				defer close(flushed)
				for v := range dirty {
					if checkpointCtx.Err() != nil {
						return
					}
					_, _ = exchange(checkpointCtx, "", nil, &healthCheckpoint{Run: job.Run, Row: v})
				}
			}()
			runner.run(measure, targets, func(v HealthMeasurement) {
				v.Finished = false
				v.ValidSamples = 0
				lk.Lock()
				result[v.ID] = v
				lk.Unlock()
				if job.Progress && len(v.Attempts) > 0 {
					v.Attempts = append([]HealthSample(nil), v.Attempts...)
					select {
					case dirty <- v:
					default:
					}
				}
			})
			stopCheckpoint()
			close(dirty)
			<-flushed
			finishMeasure()
			if run.Err() != nil {
				return
			}
			rows := make([]HealthMeasurement, 0, len(result))
			for _, t := range targets {
				if v, ok := result[t.ID]; ok {
					rows = append(rows, v)
				}
			}
			body, e := json.Marshal(rows)
			if e != nil {
				return
			}
			chunks, e := healthSplit(job.Run, body)
			if e != nil {
				return
			}
			for i := range chunks {
				for attempt := 0; ; attempt++ {
					if _, e = exchange(run, "", &chunks[i], nil); e == nil {
						break
					}
					if attempt >= 2 || !waitHealth(run, time.Second) {
						return
					}
				}
			}
			previous = job.Run
		}()
	}
}

// Storage retries never repeat a measurement. Expiration is independent of UI
// polling, including for agents that lose their outbound connection.
func (s *server) healthReconcile(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.reconcileHealth(time.Now().Unix())
		}
	}
}
func (s *server) reconcileHealth(now int64) {
	s.health.mu.Lock()
	if r := s.health.pending; r != nil && updateHealth(s.db, s.cfg.Name, *r) == nil {
		s.health.pending = nil
	}
	s.health.mu.Unlock()
	c := &s.agentHealth
	c.mu.Lock()
	defer c.mu.Unlock()
	for node, job := range c.jobs {
		if job.pending != nil {
			if updateHealth(s.db, node, *job.pending) == nil {
				delete(c.jobs, node)
			}
			continue
		}
		if job.lease.Expires > now {
			continue
		}
		r, e := findHealth(s.db, node, job.lease.Run, false)
		if errors.Is(e, sql.ErrNoRows) {
			delete(c.jobs, node)
			continue
		}
		if e != nil {
			continue
		}
		if r.State == "running" {
			r.State = "timeout"
			if job.lease.Claimed && now-job.contact > 30 {
				r.State = "transport-interrupted"
			}
			r.Ended = now
			settleHealthRun(&r)
			if updateHealth(s.db, node, r) != nil {
				job.pending = &r
				continue
			}
		}
		delete(c.jobs, node)
	}
}

func healthAttemptPrefix(a, b []HealthSample) bool {
	if len(a) > len(b) {
		return false
	}
	for i, v := range a {
		w := b[i]
		if v.Failure != w.Failure || (v.MS == nil) != (w.MS == nil) || v.MS != nil && *v.MS != *w.MS {
			return false
		}
	}
	return true
}
func (s *server) persistHealthCheckpoint(w http.ResponseWriter, node string, job *remoteHealth, row HealthMeasurement) {
	r, e := findHealth(s.db, node, job.lease.Run, false)
	if e != nil {
		w.WriteHeader(500)
		return
	}
	if r.State != "running" {
		w.WriteHeader(409)
		return
	}
	if row.Planned != 0 || len(row.Attempts) == 0 || len(row.Attempts) > healthAttempts {
		w.WriteHeader(400)
		return
	}
	if !slices.Contains(job.lease.IDs, row.ID) {
		w.WriteHeader(400)
		return
	}
	var t HealthTarget
	for _, x := range s.cfg.HealthCatalog.Targets {
		if x.ID == row.ID {
			t = x
			break
		}
	}
	if t.ID == "" {
		w.WriteHeader(409)
		return
	}
	for _, a := range row.Attempts {
		if a.MS != nil {
			if a.Failure != "" || *a.MS < 0 || *a.MS > 2500 {
				w.WriteHeader(400)
				return
			}
		} else {
			switch a.Failure {
			case "refused", "timeout", "cancelled", "permission", "unavailable", "unapproved":
			default:
				w.WriteHeader(400)
				return
			}
		}
	}
	row.Province, row.Carrier, row.Protocol, row.Family = t.Province, t.Carrier, t.Protocol, t.Family
	summarizeHealth(&row)
	i := slices.IndexFunc(r.Results, func(m HealthMeasurement) bool { return m.ID == row.ID })
	if i < 0 {
		r.Results = append(r.Results, row)
	} else {
		old := r.Results[i]
		if healthAttemptPrefix(row.Attempts, old.Attempts) {
			w.WriteHeader(204)
			return
		}
		if !healthAttemptPrefix(old.Attempts, row.Attempts) {
			w.WriteHeader(409)
			return
		}
		r.Results[i] = row
	}
	r.Stats = summarizeHealthRun(r)
	if updateHealth(s.db, node, r) != nil {
		w.WriteHeader(500)
		return
	}
	w.WriteHeader(204)
}
