package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sort"
	"sync"
	"time"
)

type healthLease struct {
	Claimed                                          bool
	Run, Mode, Family, Protocol, CatalogVersion, Set string
	IDs                                              []string
	Expires                                          int64
}
type remoteHealth struct {
	lease    healthLease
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
		Version int
		Claim   string
		Chunk   *HealthChunk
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
	if in.Claim != "" {
		if in.Chunk != nil || job == nil || job.lease.Run != in.Claim || job.lease.Expires <= now || job.lease.Claimed {
			w.WriteHeader(409)
			return
		}
		job.lease.Claimed = true
		w.WriteHeader(204)
		return
	}
	if in.Chunk == nil {
		if job == nil || job.lease.Expires <= now || job.assembly.complete {
			w.WriteHeader(204)
			return
		}
		jsonOut(w, job.lease)
		return
	}
	if job == nil || job.lease.Expires <= now || !job.lease.Claimed {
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
	existing.State = "complete"
	for _, m := range rows {
		t, ok := approved[m.ID]
		if !ok || len(m.Attempts) > healthAttempts {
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
		m.Province, m.Carrier, m.Protocol, m.Family = t.Province, t.Carrier, t.Protocol, t.Family
		summarizeHealth(&m)
		if m.Status != "success" {
			existing.State = "partial"
		}
		existing.Results = append(existing.Results, m)
	}
	if len(approved) > 0 {
		existing.State = "partial"
	}
	existing.Ended = now
	if e = updateHealth(s.db, node, existing); e != nil {
		w.WriteHeader(500)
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
	if job != nil && job.lease.Expires <= now {
		if old, e := findHealth(s.db, node, job.lease.Run, false); e == nil && old.State == "running" {
			old.State = "timeout"
			old.Ended = now
			_ = updateHealth(s.db, node, old)
		}
		delete(c.jobs, node)
		job = nil
	}
	if r.Method == http.MethodGet {
		if r.URL.Query().Get("summary") == "1" {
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
		jsonOut(w, list)
		return
	}
	var in struct {
		Action, ID, Mode, Family, Protocol, Token, Routes, Batch string
		Targets, Bandwidth                                       []string
		External, AcceptBandwidth                                bool
	}
	if decode(http.MaxBytesReader(w, r.Body, 8192), &in) != nil {
		w.WriteHeader(400)
		return
	}
	switch in.Action {
	case "cancel":
		if job == nil || job.lease.Run != in.ID || job.assembly.complete {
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
		if e = updateHealth(s.db, node, existing); e != nil {
			w.WriteHeader(500)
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
	if e := insertHealth(s.db, node, in.Token, report); e != nil {
		w.WriteHeader(500)
		return
	}
	ids := make([]string, 0, len(targets))
	for _, t := range targets {
		ids = append(ids, t.ID)
	}
	if c.jobs == nil {
		c.jobs = map[string]*remoteHealth{}
	}
	c.jobs[node] = &remoteHealth{lease: healthLease{Run: report.ID, Mode: in.Mode, Family: in.Family, Protocol: in.Protocol, CatalogVersion: report.CatalogVersion, Set: healthSet(report.CatalogVersion, targets), IDs: ids, Expires: now + 300}, assembly: healthAssembly{run: report.ID}}
	jsonOut(w, report)
}

func agentHealthLoop(ctx context.Context, c Config, worker *routeWorker) {
	if c.HealthCatalog == nil || !c.EnableHealthAgent {
		return
	}
	base, e := url.Parse(c.Endpoint)
	if e != nil || base.Scheme != "https" || base.Path != "/api/report" {
		return
	}
	base.Path = "/api/health-agent"
	client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	exchange := func(run context.Context, claim string, chunk *HealthChunk) (*healthLease, error) {
		payload, _ := json.Marshal(struct {
			Version int
			Claim   string
			Chunk   *HealthChunk
		}{healthWireVersion, claim, chunk})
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
		if e = decode(io.LimitReader(resp.Body, 8192), &lease); e != nil {
			return nil, e
		}
		return &lease, nil
	}
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	var previous string
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		job, e := exchange(ctx, "", nil)
		now := time.Now().Unix()
		if e != nil || job == nil || job.Claimed || job.Run == previous || !healthToken.MatchString(job.Run) || job.Expires <= now || job.Expires > now+300 || job.CatalogVersion != c.HealthCatalog.Version {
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
			if _, e := exchange(ctx, job.Run, nil); e != nil {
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
						v, e := exchange(run, "", nil)
						if e == nil && (v == nil || v.Run != job.Run) {
							stop()
							return
						}
					}
				}
			}()
			var lk sync.Mutex
			result := map[string]HealthMeasurement{}
			newHealthBatch().run(run, targets, func(v HealthMeasurement) { lk.Lock(); result[v.ID] = v; lk.Unlock() })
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
					if _, e = exchange(run, "", &chunks[i]); e == nil {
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
