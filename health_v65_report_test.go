package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestV65EvidencePersistsWithoutPrivateTargets(t *testing.T) {
	db, e := sql.Open("sqlite3", filepath.Join(t.TempDir(), "evidence.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	store := v65JobStore{db}
	if e = store.initialize(); e != nil {
		t.Fatal(e)
	}
	const id = "synthetic-evidence-1234"
	now := time.Now()
	if _, e = store.start(id, now); e != nil {
		t.Fatal(e)
	}
	run, e := store.read(id)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.setProgress(run, 2, 0, 18, 0, now); e != nil {
		t.Fatal(e)
	}
	run, e = store.read(id)
	if e != nil {
		t.Fatal(e)
	}
	latency, e := v65SafeLatency(v65LatencyResult{ID: "PRIVATE-TARGET", Province: "JX", Carrier: "telecom", Attempts: []HealthSample{{MS: number(3)}, {Failure: "raw error for 198.51.100.9"}}})
	if e != nil {
		t.Fatal(e)
	}
	if e = store.saveEvidence(run, latency); e != nil {
		t.Fatal(e)
	}
	if e = store.setProgress(run, 3, 0, 24, 0, now); e != nil {
		t.Fatal(e)
	}
	if e = store.saveEvidence(run, latency); !errors.Is(e, errV65Stale) {
		t.Fatalf("stale phase accepted: %v", e)
	}
	run, e = store.read(id)
	if e != nil {
		t.Fatal(e)
	}
	route, e := v65SafeRoute(v65RouteResult{ID: "PRIVATE-TARGET", Province: "JX", Carrier: "telecom", Protocol: "tcp", Status: "reached", Trace: &Trace{
		Reached: true, Visible: 1, Path: "host-123.internal", Hops: []Hop{{Address: "198.51.100.9", AS: 4134}},
	}})
	if e != nil {
		t.Fatal(e)
	}
	if e = store.saveEvidence(run, route); e != nil {
		t.Fatal(e)
	}
	body, e := store.evidence(id)
	if e != nil || len(body) != 2 || body[0].Latency == nil || body[0].Latency.Attempts[1].Failure != "unavailable" || body[1].Route == nil || body[1].Route.AS[0] != 4134 {
		t.Fatalf("unexpected report shape: %+v, %v", body, e)
	}
	text, e := json.Marshal(body)
	if e != nil {
		t.Fatal(e)
	}
	for _, private := range []string{"PRIVATE-TARGET", "host-123.internal", "198.51.100.9"} {
		if strings.Contains(string(text), private) {
			t.Fatal("private target in persisted evidence")
		}
	}
}

func TestV65ShareableLocalInfoNeverStoresOpaqueInterfaceText(t *testing.T) {
	value := v65LocalReport(NetworkSettings{MTU: 1500, Congestion: "bbr", DefaultQueue: "fq", TCPReceive: "4096 131072 16777216", TCPSend: "hostname.invalid / 192.0.2.1"})
	if value.Congestion != "bbr" || value.Queue != "fq" || len(value.TCPReceive) != 3 || value.TCPSend != nil {
		t.Fatalf("unsafe or incomplete local output: %+v", value)
	}
}
