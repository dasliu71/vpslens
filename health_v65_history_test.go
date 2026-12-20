package main

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestV65HistoryComparesOnlySameScopeAndBeijingPeak(t *testing.T) {
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := v65JobStore{db}
	if e := s.initialize(); e != nil {
		t.Fatal(e)
	}
	now := time.Date(2026, 12, 20, 21, 0, 0, 0, v65Beijing)
	a := v65SixRegionFixture()
	fp := v65PlanFingerprint("JX", a, []string{"tcp-20"})
	a[0].Port++
	other := v65PlanFingerprint("JX", a, []string{"tcp-20"})
	if fp == other {
		t.Fatal("different endpoint did not alter scope")
	}
	mark := func(id, key string, at time.Time, ms float64) {
		if ok, e := s.startWithFingerprint(id, key, at); e != nil || !ok {
			t.Fatalf("start %s: %v %v", id, ok, e)
		}
		job, e := s.read(id)
		if e != nil {
			t.Fatal(e)
		}
		if e = s.setProgress(job, 2, 0, 18, 200, at); e != nil {
			t.Fatal(e)
		}
		job, e = s.read(id)
		if e != nil {
			t.Fatal(e)
		}
		row := v65LatencyResult{Province: "JX", Carrier: "telecom"}
		for i := 0; i < 20; i++ {
			row.Attempts = append(row.Attempts, HealthSample{MS: number(ms + float64(i))})
		}
		ev, e := v65SafeLatency(row)
		if e != nil {
			t.Fatal(e)
		}
		if e = s.saveEvidence(job, ev); e != nil {
			t.Fatal(e)
		}
		if _, e = db.Exec("UPDATE health_full_runs SET stage=5,done=1,total=1,ended=?,state='complete' WHERE id=?", at.Add(15*time.Minute).Unix(), id); e != nil {
			t.Fatal(e)
		}
	}
	mark("older-peak-fixture-1", fp, now.AddDate(0, 0, -3), 100)
	mark("changed-peak-fixture", other, now.AddDate(0, 0, -2), 150)
	mark("outside-peak-fixture", fp, now.AddDate(0, 0, -1).Add(-5*time.Hour), 160)
	mark("crosses-peak-fixture", fp, now.AddDate(0, 0, -1).Add(110*time.Minute), 170)
	mark("current-peak-fixture", fp, now, 120)
	cur, e := s.read("current-peak-fixture")
	if e != nil {
		t.Fatal(e)
	}
	res, e := s.compareLatency(cur, 7, true)
	if e != nil || !res.Available || res.Previous == nil || res.Previous.ID != "older-peak-fixture-1" ||
		len(res.Latency) != 1 || res.Latency[0].MedianMS != 20 || res.Latency[0].P95MS != 20 {
		t.Fatalf("comparison mixed incompatible evidence: %+v %v", res, e)
	}
	unfiltered, e := s.compareLatency(cur, 30, false)
	if e != nil || unfiltered.Previous == nil || unfiltered.Previous.ID != "crosses-peak-fixture" {
		t.Fatalf("unexpected normal window: %+v %v", unfiltered, e)
	}
	history, e := s.history(now.Add(time.Hour), 7, true)
	if e != nil || len(history) != 3 || history[0].ID != "current-peak-fixture" {
		t.Fatalf("unexpected peak history %v %v", history, e)
	}
	mark("legacy-no-identity-1", "", now.Add(20*time.Minute), 100)
	missing, e := s.read("legacy-no-identity-1")
	if e != nil {
		t.Fatal(e)
	}
	res, e = s.compareLatency(missing, 7, true)
	if e != nil || res.Available || res.Reason != "no-measurement-identity" {
		t.Fatalf("old run incorrectly compared: %+v %v", res, e)
	}
}

func TestV65ReceiptCannotRestartTheSameBudgetAfterCancellation(t *testing.T) {
	db, e := sql.Open("sqlite3", filepath.Join(t.TempDir(), "receipt.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	now := time.Now()
	s := v65JobStore{db}
	if e = s.initialize(); e != nil {
		t.Fatal(e)
	}
	approval := v65ApprovalFixture(now)
	receipt := v65ReceiptKey(approval)
	id := "receipt-fixture-first"
	if !s.receiptUnused(receipt) {
		t.Fatal("new receipt unexpectedly consumed")
	}
	if ok, e := s.startWithReceipt(id, "", receipt, now); e != nil || !ok {
		t.Fatalf("start: %v %v", ok, e)
	}
	job, e := s.read(id)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.finish(job, "cancelled", now.Add(time.Minute)); e != nil {
		t.Fatal(e)
	}
	approval.BidirectionalLimit--
	if v65ReceiptKey(approval) != receipt {
		t.Fatal("editing the cap unlocked the same attestation")
	}
	if ok, e := s.startWithReceipt("receipt-fixture-replay", "", receipt, now.Add(time.Minute)); !errors.Is(e, errV65ReceiptUsed) || ok {
		t.Fatalf("same budget was reused: %v %v", ok, e)
	}
	if _, e = s.read("receipt-fixture-replay"); !errors.Is(e, sql.ErrNoRows) {
		t.Fatalf("rejected trial left active job: %v", e)
	}
}
