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
