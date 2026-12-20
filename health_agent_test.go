package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAgentHealthPinnedLeaseAndChunkNodeIsolation(t *testing.T) {
	key := strings.Repeat("a", 40)
	other := strings.Repeat("b", 40)
	cat := HealthCatalog{Version: "fixture", Targets: []HealthTarget{{ID: "t", Alias: "test", Address: "59.43.1.1", Source: "synthetic", Province: "JX", Carrier: "telecom", Protocol: "tcp", Family: "IPv4", Port: 443, VerifiedAt: "2026-01-01T00:00:00Z"}}}
	s := newServer(testDB(t), Config{Name: "hub", Agents: map[string]string{"one": key, "two": other}, HealthCatalog: &cat})
	s.health.ctx = context.Background()
	s.admin = strings.Repeat("r", 40)
	h := s.handler()
	send := func(node, token string, chunk *HealthChunk) *httptest.ResponseRecorder {
		b, _ := json.Marshal(struct {
			Version int
			Chunk   *HealthChunk
		}{1, chunk})
		r := httptest.NewRequest("POST", "http://localhost/api/health-agent", bytes.NewReader(b))
		r.Header.Set("X-Node", node)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := send("one", other, nil); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := send("one", key, nil); w.Code != 204 {
		t.Fatal(w.Code)
	}
	r := httptest.NewRequest("POST", "http://localhost/api/health?node=one", strings.NewReader(`{"Action":"start","Mode":"national","Protocol":"tcp","Family":"IPv4","Token":"fixture-run-0001"}`))
	w := httptest.NewRecorder()
	s.remoteHealthAPI(w, r, "one")
	var run HealthRun
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &run) != nil || run.Configured != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
	w = send("one", key, nil)
	var lease healthLease
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &lease) != nil || lease.Run != run.ID || lease.Set != healthSet("fixture", cat.Targets) {
		t.Fatal(w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), cat.Targets[0].Address) {
		t.Fatal("remote lease exposed an address")
	}
	claim := httptest.NewRequest("POST", "http://localhost/api/health-agent", strings.NewReader(fmt.Sprintf(`{"Version":1,"Claim":%q}`, run.ID)))
	claim.Header.Set("X-Node", "one")
	claim.Header.Set("Authorization", "Bearer "+key)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, claim)
	if w.Code != 204 {
		t.Fatal("claim refused", w.Code)
	}
	sample := HealthMeasurement{ID: "t", Attempts: []HealthSample{{MS: number(1)}, {MS: number(2)}, {MS: number(3)}, {MS: number(2)}, {MS: number(2)}}}
	payload, _ := json.Marshal([]HealthMeasurement{sample})
	chunks, _ := healthSplit(run.ID, payload)
	if w := send("two", other, &chunks[0]); w.Code != 409 {
		t.Fatal(w.Code)
	}
	if w := send("one", key, &chunks[0]); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := send("one", key, &chunks[0]); w.Code != 204 {
		t.Fatal("idempotence", w.Code)
	}
	out, e := findHealth(s.db, "one", run.ID, false)
	if e != nil || out.State != "complete" || len(out.Results) != 1 || out.Results[0].Median == nil || *out.Results[0].Median != 2 {
		t.Fatal(out, e)
	}
	if _, e := findHealth(s.db, "two", run.ID, false); e == nil {
		t.Fatal("cross-node result")
	}
}
