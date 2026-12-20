package main

import (
	"context"
	"errors"
	"sync"
	"time"
)

type v65JobProgress func(done, total int, wireBytes uint64) error
type v65SaveEvidence func(v65Evidence) error

// A fully attempted stage can fall short without suppressing all later work.
var errV65StagePartial = errors.New("full check stage did not meet acceptance")
var errV65ProbeBusy = errors.New("another or scheduled diagnosis has priority")

const v65JobTimeout = 20 * time.Minute

func v65AdmitAgainstScheduled(w *routeWorker, scheduled bool, now time.Time) (func(), error) {
	if (scheduled && (w.running.Load() || nextRoute(now).Sub(now) <= v65JobTimeout+time.Minute)) || !w.diagnostic.TryLock() {
		return nil, errV65ProbeBusy
	}
	// A scheduled/first-run trigger may have queued since the first check.
	if scheduled && w.running.Load() {
		w.diagnostic.Unlock()
		return nil, errV65ProbeBusy
	}
	return w.diagnostic.Unlock, nil
}

type v65JobStage struct {
	// Run reports results synchronously from a single goroutine and obeys
	// ctx. It returns the expected total and last measured cumulative bytes
	// through publish; a stage is never counted complete on a bare nil error.
	Run func(ctx context.Context, publish v65JobProgress, save v65SaveEvidence) error
}

type v65JobWorker struct {
	manual           v65ManualBudget
	store            v65JobStore
	fingerprint      string
	receipt          string
	measurementScope string
	admit            func() (func(), error)
	mu               sync.Mutex
	id               string
	cancel           context.CancelFunc
	closed           bool
	done             chan struct{}
}

func (w *v65JobWorker) start(lifetime context.Context, id string, stages [5]v65JobStage) (bool, error) {
	return w.startInBatch(lifetime, id, "", stages)
}
func (w *v65JobWorker) startInBatch(lifetime context.Context, id, batch string, stages [5]v65JobStage) (bool, error) {
	if lifetime == nil || lifetime.Err() != nil {
		return false, errors.New("invalid health worker lifetime")
	}
	for _, stage := range stages {
		if stage.Run == nil {
			return false, errors.New("full check stage unavailable")
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.id != "" {
		return false, nil
	}
	release := func() {}
	if w.admit != nil {
		var e error
		release, e = w.admit()
		if e != nil {
			return false, e
		}
	}
	started, err := w.store.startReserved(id, w.fingerprint, w.receipt, batch, time.Now(), w.manual)
	if err != nil || !started {
		release()
		return started, err
	}
	ctx, cancel := context.WithTimeout(lifetime, v65JobTimeout)
	w.id, w.cancel, w.done = id, cancel, make(chan struct{})
	go func() {
		defer func() {
			cancel()
			release()
			w.mu.Lock()
			close(w.done)
			w.id, w.cancel, w.done = "", nil, nil
			w.mu.Unlock()
		}()
		w.run(ctx, id, stages)
	}()
	return true, nil
}

func (w *v65JobWorker) stop(id string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.id != id || w.cancel == nil {
		return false
	}
	w.cancel()
	return true
}

func (w *v65JobWorker) shutdown(ctx context.Context) error {
	w.mu.Lock()
	w.closed = true
	if w.cancel != nil {
		w.cancel()
	}
	done := w.done
	w.mu.Unlock()
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (w *v65JobWorker) run(ctx context.Context, id string, stages [5]v65JobStage) {
	job, e := w.store.read(id)
	if e != nil {
		return
	}
	state := "failed"
	defer func() {
		if errors.Is(ctx.Err(), context.Canceled) {
			state = "cancelled"
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			state = "partial"
		}
		// If an update succeeded but its readback failed, re-read the row
		// before closing it. A persistent DB failure leaves it recoverable
		// as interrupted; it cannot start another job silently.
		if latest, e := w.store.read(id); e == nil {
			_ = w.store.finish(latest, state, time.Now())
		}
	}()
	partial := false
	for index, stage := range stages {
		stageNo := index + 1
		var publishErr error
		publish := func(done, total int, bytes uint64) error {
			if publishErr != nil {
				return publishErr
			}
			if publishErr = ctx.Err(); publishErr != nil {
				return publishErr
			}
			if publishErr = w.store.setProgress(job, stageNo, done, total, bytes, time.Now()); publishErr != nil {
				return publishErr
			}
			job, publishErr = w.store.read(id)
			return publishErr
		}
		if e = publish(0, 0, job.Bytes); e != nil {
			return
		}
		save := func(entry v65Evidence) error {
			if publishErr != nil {
				return publishErr
			}
			if publishErr = ctx.Err(); publishErr != nil {
				return publishErr
			}
			publishErr = w.store.saveEvidence(job, entry)
			return publishErr
		}
		e = stage.Run(ctx, publish, save)
		if errors.Is(e, errV65StagePartial) {
			partial = true
			e = nil
		}
		if e != nil || publishErr != nil || job.Total == 0 || job.Done != job.Total {
			if stageNo > 1 || job.Done > 0 {
				state = "partial"
			}
			return
		}
	}
	state = "complete"
	if partial {
		state = "partial"
	}
}
