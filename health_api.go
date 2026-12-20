package main

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"
)

// 93 IDs × 40 runes × 4 UTF-8 bytes, plus a bounded JSON envelope.
const healthRequestBytes = 20 * 1024
const healthLeaseBytes = 20 * 1024

var healthToken = regexp.MustCompile("^[a-zA-Z0-9_-]{16,64}$")

type healthControl struct {
	measurement *healthBatch     // internal fixture injection; production uses fixed runner
	routeClock  func() time.Time // deterministic schedule-boundary fixtures
	ctx         context.Context
	mu          sync.Mutex
	current     string
	pending     *HealthRun
	cancel      context.CancelFunc
	wait        sync.WaitGroup
}

func (s *server) healthTargets(mode, family, protocol string, ids []string) ([]HealthTarget, error) {
	if mode == "common" {
		if len(ids) != 0 || family != "IPv4" && family != "IPv6" || protocol != "tcp" && protocol != "icmp" {
			return nil, errors.New("invalid common options")
		}
		var out []HealthTarget
		add := func(k, target string, port int) {
			a, e := netip.ParseAddr(target)
			if e != nil || !publicIP(a) || a.Zone() != "" || a.Is4In6() || family == "IPv4" != a.Is4() {
				return
			}
			out = append(out, HealthTarget{ID: k, Alias: k, Address: a.String(), Port: port, Family: family, Protocol: protocol})
		}
		if protocol == "tcp" {
			for k, v := range s.cfg.Targets {
				host, p, e := net.SplitHostPort(v)
				port, err := strconv.Atoi(p)
				if e == nil && err == nil && port > 0 && port < 65536 {
					add(k, host, port)
				}
			}
		} else {
			for k, v := range s.cfg.ICMP {
				add(k, v, 0)
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
		return out, nil
	}
	if s.cfg.HealthCatalog == nil {
		if mode == "national" && len(ids) == 0 && (family == "IPv4" || family == "IPv6") && (protocol == "tcp" || protocol == "icmp") {
			return nil, nil
		}
		return nil, errors.New("no catalog")
	}
	return s.cfg.HealthCatalog.selectTargets(mode, family, protocol, ids)
}

func (s *server) healthAPI(w http.ResponseWriter, r *http.Request) {
	node := r.URL.Query().Get("node")
	if s.health.ctx == nil || !s.known(node) {
		w.WriteHeader(404)
		return
	}
	if node != s.cfg.Name {
		s.remoteHealthAPI(w, r, node)
		return
	}
	if r.Method == http.MethodGet {
		if r.URL.Query().Get("summary") == "1" {
			summary, e := healthSummary(s.db, node)
			s.health.mu.Lock()
			if p := s.health.pending; p != nil {
				summary = summarizeHealthRun(*p)
				summary.State = "storage-pending"
			}
			s.health.mu.Unlock()
			if e != nil {
				w.WriteHeader(500)
				return
			}
			jsonOut(w, summary)
			return
		}

		if r.URL.Query().Get("catalog") == "1" {
			var list []HealthTarget
			if c := s.cfg.HealthCatalog; c != nil {
				for _, t := range c.Targets {
					list = append(list, HealthTarget{ID: t.ID, Alias: t.Alias, Province: t.Province, Carrier: t.Carrier, Protocol: t.Protocol, Family: t.Family})
				}
			}
			var bands []map[string]string
			queries := false
			if c := s.cfg.HealthServices; c != nil {
				queries = c.Egress != nil || c.STUN != nil
				for _, b := range c.Bandwidth {
					bands = append(bands, map[string]string{"ID": b.ID, "Region": b.Region})
				}
			}
			if s.cfg.HealthServices == nil {
				queries = true
				for _, v := range publicSites {
					bands = append(bands, map[string]string{"ID": v.ID, "Region": v.Region})
				}
			}
			returnTargets := []map[string]string{}
			for id, addr := range s.cfg.Returns {
				if ip, e := netip.ParseAddr(addr); e == nil {
					family := "IPv6"
					if ip.Is4() {
						family = "IPv4"
					}
					returnTargets = append(returnTargets, map[string]string{"ID": id, "Family": family})
				}
			}
			sort.Slice(returnTargets, func(i, j int) bool { return returnTargets[i]["ID"] < returnTargets[j]["ID"] })
			jsonOut(w, map[string]any{"PublicServices": s.cfg.HealthServices == nil, "Directory": s.cfg.HealthCatalog == nil || len(s.cfg.HealthCatalog.Targets) == 0, "ReturnTargets": returnTargets, "Regions": healthRegions, "Carriers": healthCarriers, "Targets": list, "Queries": queries, "Bandwidth": bands})
			return
		}
		runs, e := listHealth(s.db, node)
		s.health.mu.Lock()
		if p := s.health.pending; p != nil {
			for i := range runs {
				if runs[i].ID == p.ID {
					runs[i] = *p
					runs[i].State = "storage-pending"
				}
			}
		}
		s.health.mu.Unlock()
		if e != nil {
			w.WriteHeader(500)
			return
		}
		jsonOut(w, runs)
		return
	}
	var in struct {
		PublicServices                                                    bool
		UseDirectory                                                      bool
		Region                                                            string
		External, AcceptBandwidth                                         bool
		Bandwidth                                                         []string
		Action, ID, Token, Mode, Protocol, Family, Routes, RetryOf, Batch string
		Targets, RouteIDs                                                 []string
	}
	if decode(http.MaxBytesReader(w, r.Body, healthRequestBytes), &in) != nil {
		http.Error(w, "invalid health request or byte budget exceeded", http.StatusBadRequest)
		return
	}
	c := &s.health
	c.mu.Lock()
	defer c.mu.Unlock()
	switch in.Action {
	case "cancel":
		if c.current != in.ID || c.cancel == nil {
			w.WriteHeader(404)
			return
		}
		c.cancel()
		w.WriteHeader(204)
		return
	case "delete":
		if in.ID == "" || c.current == in.ID || c.pending != nil && c.pending.ID == in.ID {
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
	// A retry is a latency-only operation owned by the parent report.
	// Ignore unrelated known form options (including from older clients).
	if in.RetryOf != "" {
		in.Mode, in.Family, in.Protocol, in.Routes, in.Batch = "", "", "", "skip", ""
		in.PublicServices = false
		in.External, in.AcceptBandwidth = false, false
		in.RouteIDs, in.Targets, in.Bandwidth = nil, nil, nil
	}
	if in.Routes == "" {
		in.Routes = "reference"
	}
	if in.Routes != "matrix" && in.Routes != "skip" && in.Routes != "reference" && in.Routes != "retest" && in.Routes != "deep" {
		w.WriteHeader(400)
		return
	}
	if in.Routes == "deep" {
		if len(in.RouteIDs) < 1 || len(in.RouteIDs) > 2 {
			w.WriteHeader(400)
			return
		}
		seen := map[string]bool{}
		for _, id := range in.RouteIDs {
			ip, e := netip.ParseAddr(s.cfg.Returns[id])
			if seen[id] || e != nil || ip.Is4() != (in.Family == "IPv4") {
				w.WriteHeader(400)
				return
			}
			seen[id] = true
		}
	} else if len(in.RouteIDs) > 0 {
		w.WriteHeader(400)
		return
	}
	if !healthToken.MatchString(in.Token) || in.Batch != "" && !healthToken.MatchString(in.Batch) {
		w.WriteHeader(400)
		return
	}
	if existing, e := findHealth(s.db, node, in.Token, true); e == nil {
		jsonOut(w, existing)
		return
	} else if !errors.Is(e, sql.ErrNoRows) {
		w.WriteHeader(500)
		return
	}
	if c.pending != nil {
		http.Error(w, "previous health report awaits storage", http.StatusServiceUnavailable)
		return
	}
	if c.current != "" {
		existing, e := findHealth(s.db, node, c.current, false)
		if e != nil {
			w.WriteHeader(500)
			return
		}
		jsonOut(w, existing)
		return
	}
	var last int64
	if e := s.db.QueryRow("SELECT coalesce(max(stamp),0) FROM health_cooldown WHERE node=?", node).Scan(&last); e != nil {
		w.WriteHeader(500)
		return
	}
	now := time.Now().Unix()
	if now-last < 300 {
		w.WriteHeader(429)
		return
	}
	if in.PublicServices {
		if s.cfg.HealthServices != nil || len(in.Bandwidth) > 3 || len(in.Bandwidth) > 0 && !in.AcceptBandwidth {
			w.WriteHeader(400)
			return
		}
	} else if in.External && (s.cfg.HealthServices == nil || s.cfg.HealthServices.Egress == nil && s.cfg.HealthServices.STUN == nil) || len(in.Bandwidth) > 3 || len(in.Bandwidth) > 0 && (!in.AcceptBandwidth || s.cfg.HealthServices == nil) {
		w.WriteHeader(400)
		return
	}
	if len(in.Bandwidth) > 0 {
		available := map[string]bool{}
		if in.PublicServices {
			for _, v := range publicSites {
				available[v.ID] = true
			}
		} else {
			for _, v := range s.cfg.HealthServices.Bandwidth {
				available[v.ID] = true
			}
		}
		for _, id := range in.Bandwidth {
			if !available[id] {
				w.WriteHeader(400)
				return
			}
			delete(available, id)
		}
	}
	var retry *HealthRun
	if in.RetryOf != "" {
		old, e := findHealth(s.db, node, in.RetryOf, false)
		if e != nil || old.State == "running" || len(in.Targets) != 0 {
			w.WriteHeader(400)
			return
		}
		retry = &old
		in.Mode, in.Family, in.Protocol, in.Routes = old.Mode, old.Family, old.Protocol, "skip"
		in.External = false
		in.Bandwidth = nil
		if old.Mode == "custom" {
			in.Targets = append(in.Targets, old.OriginalIDs...)
			if len(in.Targets) == 0 {
				for _, m := range old.Results {
					in.Targets = append(in.Targets, m.ID)
				}
			}
		}
	}
	targets, e := s.healthTargets(in.Mode, in.Family, in.Protocol, in.Targets)
	if retry != nil && retry.CatalogVersion == regionalVersion {
		in.UseDirectory = true
	}
	if in.UseDirectory {
		if e != nil || in.Mode != "national" || in.Protocol != "tcp" || (s.cfg.HealthCatalog != nil && len(s.cfg.HealthCatalog.Targets) > 0) || in.Batch != "" {
			w.WriteHeader(400)
			return
		}
		targets = pinPublicDirectory(r.Context(), in.Family)
	}
	matrix := in.Routes == "matrix"
	if matrix {
		if in.Region == "" {
			in.Region = "JX"
		}
		if !in.UseDirectory || !slices.Contains(healthRegions, in.Region) || slices.Contains([]string{"BJ", "SH", "GD"}, in.Region) {
			w.WriteHeader(400)
			return
		}
	}
	original := append([]HealthTarget(nil), targets...)
	catalogVersion := ""
	if in.UseDirectory {
		catalogVersion = regionalVersion
	}
	if !in.UseDirectory && in.Mode != "common" && s.cfg.HealthCatalog != nil {
		catalogVersion = s.cfg.HealthCatalog.Version
	}
	if e == nil && retry != nil {
		originalSet := retry.OriginalSet
		if originalSet == "" {
			originalSet = retry.TargetSet
		}
		if retry.CatalogVersion != catalogVersion || originalSet != sum(s.admin+"health/"+healthSet(catalogVersion, targets)) {
			http.Error(w, "catalog changed; review current targets and start a new check", http.StatusConflict)
			return
		}
		bad := map[string]bool{}
		for _, id := range retry.SelectedIDs {
			bad[id] = true
		}
		for _, m := range retry.Results {
			bad[m.ID] = !m.Finished || m.Status != "success"
		}
		selected := targets[:0]
		for _, t := range targets {
			if bad[t.ID] {
				selected = append(selected, t)
			}
		}
		targets = selected
		if len(targets) == 0 {
			w.WriteHeader(400)
			return
		}
	}
	if e != nil {
		if retry != nil {
			http.Error(w, "catalog changed; review current targets and start a new check", 409)
			return
		}
		w.WriteHeader(400)
		return
	}
	report := HealthRun{ID: randomID(), Batch: in.Batch, State: "running", Started: now, Mode: in.Mode, Family: in.Family, Protocol: in.Protocol, Configured: len(targets), Network: readNetworkSettings(), Results: []HealthMeasurement{}}

	report.CatalogVersion = catalogVersion
	report.TargetSet = sum(s.admin + "health/" + healthSet(report.CatalogVersion, targets))
	if retry != nil {
		report.OriginalSet = sum(s.admin + "health/" + healthSet(report.CatalogVersion, original))
	}
	setHealthSelection(&report, original, targets)
	report.PlannedPaths = len(s.healthPathIDs(in.Routes, in.Family, in.RouteIDs))
	if matrix {
		report.PlannedPaths = 24
	}
	report.PlannedExternal = len(in.Bandwidth)
	if in.External && in.PublicServices {
		report.PlannedExternal += 3
	} else if in.External {
		svc := s.cfg.HealthServices
		if svc.Egress != nil {
			report.PlannedExternal++
		}
		if svc.BGP != nil {
			report.PlannedExternal++
		}
		if svc.STUN != nil {
			report.PlannedExternal++
		}
	}
	if len(targets) == 0 && (in.Mode == "national" || len(s.healthPathIDs(in.Routes, in.Family, in.RouteIDs)) == 0 && report.PlannedExternal == 0) {
		http.Error(w, "no matching targets", 422)
		return
	}
	report.Stats = summarizeHealthRun(report)
	if retry != nil {
		report.Parent = retry.ID
	}
	scheduleNow := time.Now()
	if c.routeClock != nil {
		scheduleNow = c.routeClock()
	}
	if len(s.cfg.Returns) > 0 && (s.ctx.running.Load() || nextRoute(scheduleNow).Sub(scheduleNow) <= 5*time.Minute) || !s.ctx.diagnostic.TryLock() {
		w.WriteHeader(409)
		return
	}
	if e := insertHealth(s.db, node, in.Token, report); e != nil {
		s.ctx.diagnostic.Unlock()
		w.WriteHeader(500)
		return
	}
	c.current = report.ID
	ctx, cancel := context.WithTimeout(c.ctx, 14*time.Minute)
	c.cancel = cancel
	c.wait.Add(1)
	out := report
	go func() {
		defer c.wait.Done()
		defer s.ctx.diagnostic.Unlock()
		defer cancel()
		var lk sync.Mutex
		byID := map[string]HealthMeasurement{}
		var failure error
		runner := newHealthBatch()
		if c.measurement != nil {
			runner = *c.measurement
		}
		if in.UseDirectory {
			runner.ten = true
		}
		measure, stopMeasure := context.WithTimeout(ctx, 8*time.Minute)
		runner.run(measure, targets, func(m HealthMeasurement) {
			lk.Lock()
			defer lk.Unlock()
			if failure != nil {
				return
			}
			byID[m.ID] = m
			out.Results = out.Results[:0]
			for _, t := range targets {
				if done, ok := byID[t.ID]; ok {
					out.Results = append(out.Results, done)
				}
			}
			out.Stats = summarizeHealthRun(out)
			failure = updateHealth(s.db, node, out)
			if failure != nil {
				cancel()
			}
		})
		measureTimedOut := errors.Is(measure.Err(), context.DeadlineExceeded)
		stopMeasure()
		if failure != nil {
			out.State = "failed"
		} else if measureTimedOut {
			out.State = "timeout"
		}
		if ctx.Err() == nil {
			if matrix {
				out.Paths = regionalRoutes(ctx, targets, in.Region, s.cfg.EntranceRecords)
			} else {
				out.Paths = s.healthPaths(ctx, in.Routes, in.Family, in.RouteIDs)
			}
			if in.PublicServices {
				out.External = s.publicChecks(ctx, in.Family, in.External, in.Bandwidth)
			} else {
				out.External = s.healthExternal(ctx, in.External, in.Bandwidth)
			}
		}
		if ctx.Err() != nil && out.State != "failed" {
			switch {
			case c.ctx.Err() != nil:
				out.State = "interrupted"
			case errors.Is(ctx.Err(), context.DeadlineExceeded):
				out.State = "timeout"
			default:
				out.State = "cancelled"
			}
		}
		out.Ended = time.Now().Unix()
		settleHealthRun(&out)
		c.mu.Lock()
		if e := updateHealth(s.db, node, out); e != nil {
			c.pending = &out
		}
		c.current = ""
		c.cancel = nil
		c.mu.Unlock()
	}()
	jsonOut(w, report)
}
