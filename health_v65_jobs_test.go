package main

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestV65JobProgressSurvivesReopenAndRestart(t *testing.T) {
	file := filepath.Join(t.TempDir(), "synthetic.db")
	db, e := sql.Open("sqlite3", file)
	if e != nil {
		t.Fatal(e)
	}
	s := v65JobStore{db}
	if e = s.initialize(); e != nil {
		t.Fatal(e)
	}
	at := time.Unix(100, 0)
	id := "synthetic-run-123456"
	if ok, e := s.start(id, at); e != nil || !ok {
		t.Fatalf("start: %v %v", ok, e)
	}
	if ok, e := s.start("another-run-123456", at); e != nil || ok {
		t.Fatalf("second active accepted: %v %v", ok, e)
	}
	if ok, e := s.start(id, at); e != nil || ok {
		t.Fatalf("duplicate accepted: %v %v", ok, e)
	}
	initial, e := s.read(id)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.setProgress(initial, 1, 2, 4, 64, at.Add(time.Second)); e != nil {
		t.Fatal(e)
	}
	if e = s.setProgress(initial, 1, 1, 4, 0, at); !errors.Is(e, errV65Stale) {
		t.Fatalf("stale write accepted: %v", e)
	}
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	db, e = sql.Open("sqlite3", file)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s = v65JobStore{db}
	before, e := s.read("")
	if e != nil || before.ID != id || before.State != "running" || before.Done != 2 || before.Total != 4 || before.Bytes != 64 {
		t.Fatalf("reopening reset progress: %+v, %v", before, e)
	}
	if e = s.recover(at.Add(2 * time.Second)); e != nil {
		t.Fatal(e)
	}
	after, e := s.read(id)
	if e != nil || after.State != "interrupted" || after.Bytes != 64 || after.Done != 2 || after.Ended != 102 {
		t.Fatalf("restart lost proof or started a new check: %+v, %v", after, e)
	}
	if e = s.setProgress(before, 2, 0, 18, 64, at); !errors.Is(e, errV65Stale) {
		t.Fatalf("interrupted job resumed itself: %v", e)
	}
	if ok, e := s.start("another-run-123456", at.Add(time.Minute)); e != nil || !ok {
		t.Fatalf("explicit new check blocked: %v %v", ok, e)
	}
}

func TestV65WorkerPersistsAndStopsIndependentlyOfClient(t *testing.T) {
	db, e := sql.Open("sqlite3", filepath.Join(t.TempDir(), "worker.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	w := v65JobWorker{store: v65JobStore{db}}
	if e = w.store.initialize(); e != nil {
		t.Fatal(e)
	}
	defer w.shutdown(context.Background())
	stageReady := make(chan struct{})
	var stages [5]v65JobStage
	for i := range stages {
		stages[i] = v65JobStage{Run: func(_ context.Context, p v65JobProgress, _ v65SaveEvidence) error { return p(1, 1, 64) }}
	}
	stages[1] = v65JobStage{Run: func(ctx context.Context, p v65JobProgress, _ v65SaveEvidence) error {
		if e := p(2, 18, 128); e != nil {
			return e
		}
		close(stageReady)
		<-ctx.Done()
		return ctx.Err()
	}}
	id := "synthetic-worker-1234"
	if ok, e := w.start(context.Background(), id, stages); e != nil || !ok {
		t.Fatalf("start: %v, %v", ok, e)
	}
	select {
	case <-stageReady:
	case <-time.After(time.Second):
		t.Fatal("worker did not persist stage 2")
	}
	read, e := w.store.read("")
	if e != nil || read.ID != id || read.State != "running" || read.Stage != 2 || read.Done != 2 || read.Bytes != 128 {
		t.Fatalf("fresh reader lacked live progress: %+v, %v", read, e)
	}
	if w.stop("different-worker-123") || !w.stop(id) {
		t.Fatal("wrong cancellation routing")
	}
	limit, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if e = w.shutdown(limit); e != nil {
		t.Fatal(e)
	}
	read, e = w.store.read(id)
	if e != nil || read.State != "cancelled" || read.Done != 2 || read.Stage != 2 || read.Bytes != 128 {
		t.Fatalf("cancellation lost data: %+v, %v", read, e)
	}
}

func TestV65WorkerAttemptsLaterStagesAfterPartialMeasurement(t *testing.T) {
	db, e := sql.Open("sqlite3", filepath.Join(t.TempDir(), "partial.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := v65JobStore{db}
	if e = s.initialize(); e != nil {
		t.Fatal(e)
	}
	w := v65JobWorker{store: s}
	id := "synthetic-partial-12345"
	if ok, e := s.start(id, time.Now()); e != nil || !ok {
		t.Fatalf("start: %v, %v", ok, e)
	}
	var stages [5]v65JobStage
	var stageCalls []int
	for i := range stages {
		stages[i] = v65JobStage{Run: func(_ context.Context, p v65JobProgress, _ v65SaveEvidence) error {
			stageCalls = append(stageCalls, i+1)
			if e := p(1, 1, uint64(i+1)); e != nil {
				return e
			}
			if i == 1 {
				return errV65StagePartial
			}
			return nil
		}}
	}
	w.run(context.Background(), id, stages)
	run, e := s.read(id)
	if e != nil || run.State != "partial" || run.Stage != 5 || run.Done != 1 || len(stageCalls) != 5 {
		t.Fatalf("later checks did not run or acceptance overstated: %+v, %v, %v", run, stageCalls, e)
	}
}

func TestV65ScheduledWindowAndExistingDiagnosticsTakePriority(t *testing.T) {
	w := newWorker()
	before := time.Date(2026, 12, 20, 12, 50, 0, 0, time.UTC)
	if _, err := v65AdmitAgainstScheduled(w, true, before); err != errV65ProbeBusy {
		t.Fatalf("scheduled window not protected: %v", err)
	}
	early := before.Add(-time.Hour)
	w.running.Store(true)
	if _, err := v65AdmitAgainstScheduled(w, true, early); err != errV65ProbeBusy {
		t.Fatalf("queued routine check not protected: %v", err)
	}
	w.running.Store(false)
	release, err := v65AdmitAgainstScheduled(w, true, early)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v65AdmitAgainstScheduled(w, false, early); err != errV65ProbeBusy {
		t.Fatalf("active shared lock not protected: %v", err)
	}
	release()
	release, err = v65AdmitAgainstScheduled(w, false, early)
	if err != nil {
		t.Fatal(err)
	}
	release()
}
