package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestReviewHealthLeaseUTF8(t *testing.T) {
	cat := HealthCatalog{Version: "fixture"}
	var ids []string
	for i := 0; i < 93; i++ {
		id := strings.Repeat([]string{"测", "𐐀"}[i%2], 38) + fmt.Sprintf("%02d", i)
		ids = append(ids, id)
		cat.Targets = append(cat.Targets, HealthTarget{ID: id, Alias: "fixture", Address: "59.43.1.1", Source: "synthetic", Protocol: "tcp", Family: "IPv4", Port: 443, VerifiedAt: "2026-01-01T00:00:00Z"})
	}
	s := newServer(testDB(t), Config{Name: "hub", Agents: map[string]string{"agent": strings.Repeat("a", 40)}, HealthCatalog: &cat})
	s.health.ctx = context.Background()
	s.agentHealth.peers = map[string]int64{"agent": time.Now().Unix()}
	body, _ := json.Marshal(map[string]any{"Action": "start", "Mode": "custom", "Family": "IPv4", "Protocol": "tcp", "Targets": ids, "Token": "long-id-review-001"})
	if len(body) <= 8192 {
		t.Fatal(len(body))
	}
	r := httptest.NewRequest("POST", "/api/health", bytes.NewReader(body))
	w := httptest.NewRecorder()
	s.remoteHealthAPI(w, r, "agent")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	r = httptest.NewRequest("POST", "/api/health-agent", strings.NewReader(`{"Version":1,"Progress":true}`))
	r.Header.Set("X-Node", "agent")
	r.Header.Set("Authorization", "Bearer "+s.cfg.Agents["agent"])
	w = httptest.NewRecorder()
	s.healthAgentAPI(w, r)
	if w.Code != 200 || w.Body.Len() <= 8192 || w.Body.Len() > healthLeaseBytes {
		t.Fatal(w.Code, w.Body.Len())
	}
	var l healthLease
	if decode(w.Body, &l) != nil || len(l.IDs) != 93 || !l.Progress {
		t.Fatal("incomplete lease")
	}
}

func TestReviewCheckpointAndCancel(t *testing.T) {
	key := strings.Repeat("a", 40)
	cfg := Config{Name: "hub", Agents: map[string]string{"a": key}, HealthCatalog: &HealthCatalog{Version: "fixture", Targets: []HealthTarget{{ID: "target", Alias: "fixture", Address: "59.43.1.1", Source: "synthetic", Protocol: "tcp", Family: "IPv4", Port: 443, VerifiedAt: "2026-01-01T00:00:00Z"}}}}
	s := newServer(testDB(t), cfg)
	s.health.ctx = context.Background()
	api := func(v any, agent bool) *httptest.ResponseRecorder {
		body, _ := json.Marshal(v)
		r := httptest.NewRequest("POST", "/api/health", bytes.NewReader(body))
		w := httptest.NewRecorder()
		if agent {
			r.Header.Set("X-Node", "a")
			r.Header.Set("Authorization", "Bearer "+key)
			s.healthAgentAPI(w, r)
		} else {
			s.remoteHealthAPI(w, r, "a")
		}
		return w
	}
	api(map[string]any{"Version": 1, "Progress": true}, true)
	start := api(map[string]any{"Action": "start", "Token": "checkpoint-run-001", "Mode": "custom", "Protocol": "tcp", "Family": "IPv4", "Targets": []string{"target"}}, false)
	var r HealthRun
	if start.Code != 200 || decode(start.Body, &r) != nil {
		t.Fatal(start.Code)
	}
	if w := api(map[string]any{"Version": 1, "Claim": r.ID, "Progress": true}, true); w.Code != 204 {
		t.Fatal(w.Code)
	}
	frame := map[string]any{"Version": 1, "Progress": true, "Checkpoint": healthCheckpoint{Run: r.ID, Row: HealthMeasurement{ID: "target", Attempts: []HealthSample{{MS: number(2)}}}}}
	for i := 0; i < 2; i++ {
		if w := api(frame, true); w.Code != 204 {
			t.Fatal(w.Code)
		}
	}
	if w := api(map[string]any{"Action": "cancel", "ID": r.ID}, false); w.Code != 204 {
		t.Fatal(w.Code)
	}
	if w := api(frame, true); w.Code != 409 {
		t.Fatal(w.Code)
	}
	saved, e := findHealth(s.db, "a", r.ID, false)
	if e != nil || saved.State != "cancelled" || len(saved.Results) != 1 || len(saved.Results[0].Attempts) != 1 {
		t.Fatal(saved, e)
	}
}

func TestReviewMaskedEntranceAndSilentAccess(t *testing.T) {
	handoff := EntranceRecord{Prefix: netip.MustParsePrefix("59.43.1.0/32"), Network: 4809, Location: "fixture", Source: "synthetic", Revision: "1"}
	trace := Trace{Hops: []Hop{{TTL: 1, Address: "59.43.1.0/24", AS: 4809}, {TTL: 2, Address: "219.158.1.0/24", AS: 4837}}}
	r := routeEvidence(trace, []EntranceRecord{handoff})
	if r.Entrance != "" || r.Access != "" || r.LastVisible != "AS4837" {
		t.Fatal(r)
	}
	handoff.Prefix = netip.MustParsePrefix("59.43.1.0/24")
	r = routeEvidence(trace, []EntranceRecord{handoff})
	if r.Entrance != "fixture" || r.Access != "" || r.LastVisible != "AS4837" {
		t.Fatal(r)
	}
}

func TestReviewStorageReconcile(t *testing.T) {
	s := newServer(testDB(t), Config{Name: "hub"})
	r := HealthRun{ID: "fixture", State: "running", Started: time.Now().Unix()}
	if e := insertHealth(s.db, "hub", "fixture", r); e != nil {
		t.Fatal(e)
	}
	s.health.ctx = context.Background()
	r.State = "failed"
	s.health.pending = &r
	if _, e := s.db.Exec(`CREATE TRIGGER review_fault BEFORE UPDATE ON health_runs BEGIN SELECT RAISE(ABORT,'fixture'); END`); e != nil {
		t.Fatal(e)
	}
	s.reconcileHealth(time.Now().Unix())
	if s.health.pending == nil {
		t.Fatal("failed write lost")
	}
	if _, e := s.db.Exec("DROP TRIGGER review_fault"); e != nil {
		t.Fatal(e)
	}
	s.reconcileHealth(time.Now().Unix())
	got, e := findHealth(s.db, "hub", r.ID, false)
	if s.health.pending != nil || e != nil || got.State != "failed" {
		t.Fatal(got, e)
	}
}

func TestReviewSummaryCountsSelectedFailures(t *testing.T) {
	r := HealthRun{State: "running", External: []HealthExternalResult{{Status: "budget"}}}
	settleHealthRun(&r)
	if r.State != "failed" || r.Stats.Failed != 1 || r.Stats.Configured != 1 || r.Stats.Done != 1 {
		t.Fatal(r)
	}
}

func TestReviewNationalRetryKeepsOriginalCoverage(t *testing.T) {
	cat := HealthCatalog{Version: "fixture-a"}
	for _, p := range healthRegions {
		for _, c := range healthCarriers {
			cat.Targets = append(cat.Targets, HealthTarget{ID: p + "-" + c, Alias: "fixture", Address: "59.43.1.1", Source: "synthetic", Province: p, Carrier: c, Protocol: "tcp", Family: "IPv4", Port: 443, VerifiedAt: "2026-01-01T00:00:00Z"})
		}
	}
	s := newServer(testDB(t), Config{Name: "hub", HealthCatalog: &cat})
	s.health.ctx = context.Background()
	s.health.measurement = &healthBatch{measure: func(ctx context.Context, t HealthTarget) HealthSample {
		if t.ID == "JX-unicom" {
			return HealthSample{Failure: "timeout"}
		}
		return HealthSample{MS: number(1)}
	}}
	run := func(token, parent string) (HealthRun, int) {
		if _, e := s.db.Exec("DELETE FROM health_cooldown"); e != nil {
			t.Fatal(e)
		}
		payload := map[string]any{"Action": "start", "Mode": "national", "Protocol": "tcp", "Family": "IPv4", "Routes": "skip", "Token": token}
		if parent != "" {
			payload["RetryOf"] = parent
			payload["Routes"] = "deep"
			payload["External"] = true
			payload["Bandwidth"] = []string{"unconfirmed"}
			payload["AcceptBandwidth"] = false
		}
		in, _ := json.Marshal(payload)
		w := httptest.NewRecorder()
		s.healthAPI(w, httptest.NewRequest("POST", "/api/health?node=hub", bytes.NewReader(in)))
		if w.Code != 200 {
			return HealthRun{}, w.Code
		}
		var out HealthRun
		if e := decode(w.Body, &out); e != nil {
			t.Fatal(e)
		}
		s.health.wait.Wait()
		out, e := findHealth(s.db, "hub", out.ID, false)
		if e != nil {
			t.Fatal(e)
		}
		return out, w.Code
	}
	first, status := run("review-national-01", "")
	if status != 200 || len(first.Results) != 93 || first.Stats.Failed != 1 {
		t.Fatal(status, len(first.Results), first.Stats)
	}
	second, status := run("review-national-02", first.ID)
	if status != 200 || len(second.Results) != 1 || len(second.Coverage) != 93 || second.Parent != first.ID || second.TargetSet == first.TargetSet {
		t.Fatal(status, second)
	}
	third, status := run("review-national-03", second.ID)
	if status != 200 || len(third.Results) != 1 || third.Results[0].ID != "JX-unicom" || third.Parent != second.ID {
		t.Fatal(status, third)
	}
	cat.Version = "fixture-b"
	if _, status := run("review-national-04", third.ID); status != 409 {
		t.Fatal(status)
	}
}

func TestReviewRemoteExpiryWithoutBrowser(t *testing.T) {
	s := newServer(testDB(t), Config{Name: "hub"})
	now := time.Now().Unix()
	r := HealthRun{ID: "remote", State: "running", Started: now - 330}
	if e := insertHealth(s.db, "one", "run", r); e != nil {
		t.Fatal(e)
	}
	s.agentHealth.jobs = map[string]*remoteHealth{"one": {lease: healthLease{Run: r.ID, Expires: now, Claimed: true}, contact: now - 50}}
	if _, e := s.db.Exec(`CREATE TRIGGER remote_fault BEFORE UPDATE ON health_runs BEGIN SELECT RAISE(ABORT,'fixture'); END`); e != nil {
		t.Fatal(e)
	}
	s.reconcileHealth(now)
	w := httptest.NewRecorder()
	s.remoteHealthAPI(w, httptest.NewRequest("GET", "/api/health?summary=1", nil), "one")
	var summary HealthSummary
	if w.Code != 200 || decode(w.Body, &summary) != nil || summary.State != "storage-pending" {
		t.Fatal(w.Code, summary)
	}
	if _, e := s.db.Exec("DROP TRIGGER remote_fault"); e != nil {
		t.Fatal(e)
	}
	s.reconcileHealth(now + 1)
	s.reconcileHealth(now + 2)
	out, e := findHealth(s.db, "one", r.ID, false)
	if e != nil || out.State != "transport-interrupted" || out.Ended != now {
		t.Fatal(out, e)
	}
}

func TestReviewAgentTLSAndControlledTCP(t *testing.T) {
	key := strings.Repeat("a", 40)
	catalog := &HealthCatalog{Version: "fixture", Targets: []HealthTarget{{ID: "one", Alias: "fixture", Address: "59.43.1.1", Source: "synthetic", Protocol: "tcp", Family: "IPv4", Port: 443, VerifiedAt: "2026-01-01T00:00:00Z"}}}
	s := newServer(testDB(t), Config{Name: "hub", Agents: map[string]string{"agent": key}, HealthCatalog: catalog})
	s.health.ctx = context.Background()
	hub := httptest.NewTLSServer(s.handler())
	defer hub.Close()
	target, e := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	defer target.Close()
	go func() {
		for {
			c, e := target.Accept()
			if e != nil {
				return
			}
			c.Close()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	dial := net.Dialer{}
	b := healthBatch{measure: func(ctx context.Context, v HealthTarget) HealthSample {
		if v.ID != "one" {
			return HealthSample{Failure: "unapproved"}
		}
		return measureHealthTCP(ctx, target.Addr().(*net.TCPAddr).AddrPort(), dial.DialContext)
	}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		agentHealthLoopWith(ctx, Config{Name: "agent", Endpoint: hub.URL + "/api/report", Token: key, EnableHealthAgent: true, HealthCatalog: catalog}, newWorker(), hub.Client(), b, 10*time.Millisecond)
	}()
	defer func() { cancel(); <-done }()
	for {
		s.agentHealth.mu.Lock()
		ready := s.agentHealth.peers["agent"] > 0
		s.agentHealth.mu.Unlock()
		if ready {
			break
		}
		if !waitHealth(ctx, 10*time.Millisecond) {
			t.Fatal("initial Agent poll")
		}
	}
	w := httptest.NewRecorder()
	s.remoteHealthAPI(w, httptest.NewRequest("POST", "/api/health", strings.NewReader(`{"Action":"start","Mode":"custom","Family":"IPv4","Protocol":"tcp","Token":"agent-tls-run-001","Targets":["one"]}`)), "agent")
	var started HealthRun
	if w.Code != 200 || decode(w.Body, &started) != nil {
		t.Fatal(w.Code)
	}
	for {
		run, e := findHealth(s.db, "agent", started.ID, false)
		if e == nil && run.State == "complete" {
			if run.Stats.Failed != 0 || len(run.Results) != 1 || len(run.Results[0].Attempts) != 5 || run.Results[0].Median == nil {
				t.Fatal(run)
			}
			break
		}
		if !waitHealth(ctx, 10*time.Millisecond) {
			t.Fatal("Agent did not commit the isolated result", run, e)
		}
	}
}
