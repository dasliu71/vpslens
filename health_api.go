package main

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"sync"
	"time"
)

var healthToken = regexp.MustCompile("^[a-zA-Z0-9_-]{16,64}$")

type healthControl struct {
	measurement *healthBatch // internal fixture injection; production uses fixed runner
	ctx         context.Context
	mu          sync.Mutex
	current     string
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
			jsonOut(w, map[string]any{"Regions": healthRegions, "Carriers": healthCarriers, "Targets": list, "Queries": queries, "Bandwidth": bands})
			return
		}
		runs, e := listHealth(s.db, node)
		if e != nil {
			w.WriteHeader(500)
			return
		}
		jsonOut(w, runs)
		return
	}
	var in struct {
		External, AcceptBandwidth                                         bool
		Bandwidth                                                         []string
		Action, ID, Token, Mode, Protocol, Family, Routes, RetryOf, Batch string
		Targets                                                           []string
	}
	if decode(http.MaxBytesReader(w, r.Body, 8192), &in) != nil {
		w.WriteHeader(400)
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
		if in.ID == "" || c.current == in.ID {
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
	if in.Routes == "" {
		in.Routes = "reference"
	}
	if in.Routes != "skip" && in.Routes != "reference" && in.Routes != "retest" {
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
	if in.External && (s.cfg.HealthServices == nil || s.cfg.HealthServices.Egress == nil && s.cfg.HealthServices.STUN == nil) || len(in.Bandwidth) > 3 || len(in.Bandwidth) > 0 && (!in.AcceptBandwidth || s.cfg.HealthServices == nil) {
		w.WriteHeader(400)
		return
	}
	if len(in.Bandwidth) > 0 {
		available := map[string]bool{}
		for _, v := range s.cfg.HealthServices.Bandwidth {
			available[v.ID] = true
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
			for _, m := range old.Results {
				in.Targets = append(in.Targets, m.ID)
			}
		}
	}
	targets, e := s.healthTargets(in.Mode, in.Family, in.Protocol, in.Targets)
	if e == nil && retry != nil {
		if retry.TargetSet != sum(s.admin+"health/"+healthSet(retry.CatalogVersion, targets)) {
			w.WriteHeader(409)
			return
		}
		bad := map[string]bool{}
		for _, m := range retry.Results {
			bad[m.ID] = m.Status != "success"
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
		w.WriteHeader(400)
		return
	}
	report := HealthRun{ID: randomID(), Batch: in.Batch, State: "running", Started: now, Mode: in.Mode, Family: in.Family, Protocol: in.Protocol, Configured: len(targets), Network: readNetworkSettings(), Results: []HealthMeasurement{}}
	if in.Mode != "common" && s.cfg.HealthCatalog != nil {
		report.CatalogVersion = s.cfg.HealthCatalog.Version
	}
	report.TargetSet = sum(s.admin + "health/" + healthSet(report.CatalogVersion, targets))
	if len(s.cfg.Returns) > 0 && (s.ctx.running.Load() || time.Until(nextRoute(time.Now())) <= 5*time.Minute) || !s.ctx.diagnostic.TryLock() {
		w.WriteHeader(409)
		return
	}
	if e := insertHealth(s.db, node, in.Token, report); e != nil {
		s.ctx.diagnostic.Unlock()
		w.WriteHeader(500)
		return
	}
	c.current = report.ID
	ctx, cancel := context.WithTimeout(c.ctx, 5*time.Minute)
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
		runner.run(ctx, targets, func(m HealthMeasurement) {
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
			failure = updateHealth(s.db, node, out)
			if failure != nil {
				cancel()
			}
		})
		out.State = "complete"
		switch {
		case failure != nil:
			out.State = "failed"
		case c.ctx.Err() != nil:
			out.State = "interrupted"
		case errors.Is(ctx.Err(), context.Canceled):
			out.State = "cancelled"
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			out.State = "timeout"
		default:
			ok := 0
			for _, m := range out.Results {
				if m.Status == "success" {
					ok++
				}
			}
			if len(out.Results) > 0 && ok == 0 {
				out.State = "failed"
			} else if ok < len(out.Results) {
				out.State = "partial"
			}
		}
		if ctx.Err() == nil {
			out.Paths = s.healthPaths(ctx, in.Routes, in.Family)
			out.External = s.healthExternal(ctx, in.External, in.Bandwidth)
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
		_ = updateHealth(s.db, node, out)
		c.mu.Lock()
		c.current = ""
		c.cancel = nil
		c.mu.Unlock()
	}()
	jsonOut(w, report)
}
