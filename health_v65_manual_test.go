package main

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestV65ManualWindow(t *testing.T) {
	now := time.Now().UTC()
	a := v65ApprovalFixture(now)
	if a.valid(now.Add(4 * time.Hour)) {
		t.Fatal("old trial still accepted")
	}
	a.Schema = 2
	a.ManualDailyLimit = v65TrialMax
	a.BidirectionalLimit = 1_000_000_000
	a.Expires = time.Time{}
	if !a.valid(now.Add(45 * 24 * time.Hour)) {
		t.Fatal("manual policy did not persist")
	}
	a.Expires = now.Add(time.Hour)
	if a.valid(now.Add(2 * time.Hour)) {
		t.Fatal("manual expiration ignored")
	}
	path := filepath.Join(t.TempDir(), "daily.db")
	open := func() v65JobStore {
		db, e := sql.Open("sqlite3", path)
		if e != nil {
			t.Fatal(e)
		}
		s := v65JobStore{db}
		if e = s.initialize(); e != nil {
			t.Fatal(e)
		}
		return s
	}
	s := open()
	b := v65ManualBudget{1000, 2000}
	run := func(id string, at time.Time, want bool) {
		ok, e := s.startReserved(id, "", "", "", at, b)
		if ok != want || want && e != nil || !want && !errors.Is(e, errV65Daily) {
			t.Fatalf("%s %v %v", id, ok, e)
		}
		if ok {
			j, e := s.read(id)
			if e != nil || s.finish(j, "cancelled", at) != nil {
				t.Fatal("cancel")
			}
		}
	}
	run("manual-check-num01", now, true)
	run("manual-check-num02", now, true)
	s.db.Close()
	s = open()
	defer s.db.Close()
	run("manual-check-num03", now, false)
	run("manual-check-num03", now.Add(25*time.Hour), true)
}
