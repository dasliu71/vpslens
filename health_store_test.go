package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestHealthStoreRestartKeepsSamplesAndIsolatesNodes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, e := openDB(path)
	if e != nil {
		t.Fatal(e)
	}
	if e = healthSchema(db); e != nil {
		t.Fatal(e)
	}
	stamp := time.Now().Unix()
	r := HealthRun{ID: "run", State: "running", Started: stamp, Results: []HealthMeasurement{{Attempts: []HealthSample{{MS: number(4)}}}}}
	if e = save(db, "a", stamp, Values{"cpu": number(2)}); e != nil {
		t.Fatal(e)
	}
	if e = insertHealth(db, "a", "same", r); e != nil {
		t.Fatal(e)
	}
	if e = insertHealth(db, "b", "same", r); e != nil {
		t.Fatal(e)
	}
	db.Close()
	db, e = openDB(path)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e = interruptHealth(db, "a"); e != nil {
		t.Fatal(e)
	}
	a, e := findHealth(db, "a", "same", true)
	if e != nil || a.State != "interrupted" || len(a.Results[0].Attempts) != 1 {
		t.Fatal(a, e)
	}
	b, e := findHealth(db, "b", "run", false)
	if e != nil || b.State != "running" {
		t.Fatal(b, e)
	}
	var count int
	if e = db.QueryRow("SELECT COUNT(*) FROM samples WHERE node='a' AND span=60").Scan(&count); e != nil || count != 1 {
		t.Fatal(count, e)
	}
}

func TestLegacyMixedReportRechecksCachedVerdict(t *testing.T) {
	db := testDB(t)
	if err := healthSchema(db); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	r := HealthRun{ID: "legacy", Started: now, Ended: now, State: "partial", Configured: 1,
		Results: []HealthMeasurement{{ID: "target", Status: "failed"}},
		Paths:   []HealthPath{{Status: "referenced", Trace: &Trace{At: now - 5}}},
	}
	for i := 0; i < healthAttempts; i++ {
		r.Results[0].Attempts = append(r.Results[0].Attempts, HealthSample{Failure: "timeout"})
	}
	if err := insertHealth(db, "hub", "fixture", r); err != nil {
		t.Fatal(err)
	}
	raw := func() string {
		var body string
		if err := db.QueryRow("SELECT payload FROM health_runs WHERE node=? AND id=?", "hub", r.ID).Scan(&body); err != nil {
			t.Fatal(err)
		}
		return body
	}
	before := raw()
	got, err := findHealth(db, "hub", r.ID, false)
	if err != nil || got.State != "partial" || got.Stats.Failed != 1 || got.Stats.Unconfirmed != 1 {
		t.Fatal(got, err)
	}
	home, err := healthSummary(db, "hub")
	if err != nil || home != got.Stats || home.State != got.State || raw() != before {
		t.Fatal(home, err)
	}
	r.Paths[0].Trace.Reached = true
	normalizeHealthRead(&r)
	if r.State != "partial" || r.Stats.Failed != 1 {
		t.Fatal(r)
	}
}
