package main

import (
	"context"
	"errors"
	"sync"
	"time"
)

var errV65WorkflowNotReady = errors.New("full check needs an approved inventory and verified traffic meter")
var errV65TrialStop = errors.New("full check stopped: wire budget or meter")

// A latched guard error carries only safe diagnostics, never raw meter errors.
type v65GuardStop struct {
	reason string
	last   uint64
}

func (s *v65GuardStop) Error() string { return errV65TrialStop.Error() }
func (s *v65GuardStop) Unwrap() error { return errV65TrialStop }

const v65MinGlobalReserve uint64 = 4 << 20

type v65Workflow struct {
	plan           v65Plan
	priority       string
	reserve        uint64
	meter          func() (v65Meter, error)
	warning        func(uint64)
	basic          func(context.Context) (NetworkSettings, error)
	packet         func(context.Context) (v65PacketEvidence, error)
	dial           tcpDial
	latencySpacing time.Duration
	routes         v65RouteAdapter
	routeRevision  string
	entrances      []EntranceRecord
}

func (w v65Workflow) prepare() ([3]v65JobStage, error) {
	var off [3]v65JobStage
	if w.meter == nil || w.basic == nil || w.routes == nil || w.warning == nil ||
		w.reserve < v65MinGlobalReserve || w.reserve >= w.plan.Budget || len(w.plan.readiness(w.priority)) != 0 {
		return off, errV65WorkflowNotReady
	}
	if _, e := v65LatencyTargets(w.priority, w.plan.Targets); e != nil {
		return off, errV65WorkflowNotReady
	}
	if _, e := v65RouteTargets(w.priority, w.plan.Targets); e != nil {
		return off, errV65WorkflowNotReady
	}
	var gate v65TrafficGate
	var stopped *v65GuardStop
	var last uint64
	use := func() (uint64, error) {
		if stopped != nil {
			return stopped.last, stopped
		}
		current, e := w.meter()
		if e != nil {
			stopped = &v65GuardStop{"counter-unavailable", last}
			return last, stopped
		}
		n, warn, stop := gate.observe(current)
		if !gate.Valid {
			stopped = &v65GuardStop{"counter-invalid", last}
			return last, stopped
		}
		last = n
		gate.warnOnce(n, warn, w.warning)
		if stop {
			stopped = &v65GuardStop{"interface-budget", n}
			return n, stopped
		}
		return n, nil
	}
	off[0].Run = func(ctx context.Context, publish v65JobProgress, save v65SaveEvidence) error {
		start, e := w.meter()
		if e != nil {
			return &v65GuardStop{"counter-unavailable", 0}
		}
		gate = newV65TrafficGate(start, w.plan.Budget, w.reserve)
		if e = publish(0, 1, 0); e != nil {
			return e
		}
		loss := false
		n, e := v65WatchLowVolume(ctx, use, func(run context.Context, _ func() (uint64, error)) error {
			local, e := w.basic(run)
			if e != nil {
				return e
			}
			if local.MTU < 576 || local.MTU > 65535 {
				return errors.New("egress MTU not verified")
			}
			entry := v65LocalReport(local)
			if w.packet != nil {
				proof, cause := w.packet(run)
				loss = cause != nil || (!proof.ExactEcho && !proof.ExactPortUnreachable) || proof.Loopback
				entry.Packet = &proof
			}
			return save(v65Evidence{Stage: 1, Slot: "local", Local: &entry})
		})
		if e != nil {
			return e
		}
		if e = publish(1, 1, n); e != nil {
			return e
		}
		if loss {
			return errV65StagePartial
		}
		return nil
	}
	off[1].Run = func(ctx context.Context, publish v65JobProgress, save v65SaveEvidence) error {
		used, e := use()
		if e != nil {
			return e
		}
		if e = publish(0, 18, used); e != nil {
			return e
		}
		_, e = v65WatchLowVolume(ctx, use, func(run context.Context, meter func() (uint64, error)) error {
			timed, cancel := context.WithCancel(run)
			defer cancel()
			done, accepted := 0, 0
			var outcome error
			_, err := v65MeasureLatencyWithSpacing(timed, w.priority, w.plan.Targets, w.dial, func(row v65LatencyResult) {
				if outcome != nil {
					return
				}
				entry, e := v65SafeLatency(row)
				if e == nil {
					e = save(entry)
				}
				if e == nil {
					var bytes uint64
					bytes, e = meter()
					if e == nil {
						done++
						e = publish(done, 18, bytes)
					}
				}
				if e != nil {
					outcome = e
					cancel()
					return
				}
				if row.Stats.Comparable {
					accepted++
				}
			}, w.latencySpacing)
			if outcome != nil {
				return outcome
			}
			if err != nil {
				return err
			}
			if accepted != 18 {
				return errV65StagePartial
			}
			return nil
		})
		return e
	}
	off[2].Run = func(ctx context.Context, publish v65JobProgress, save v65SaveEvidence) error {
		used, e := use()
		if e != nil {
			return e
		}
		if e = publish(0, 24, used); e != nil {
			return e
		}
		_, e = v65WatchLowVolume(ctx, use, func(run context.Context, meter func() (uint64, error)) error {
			timed, cancel := context.WithCancel(run)
			defer cancel()
			done, accepted := 0, 0
			var outcome error
			_, err := v65RoutesEvidence(timed, w.priority, w.plan.Targets, w.routes, w.entrances, func(row v65RouteResult) {
				if outcome != nil || row.Status == "not-run" {
					return
				}
				entry, e := v65SafeRoute(row)
				if e == nil {
					e = save(entry)
				}
				if e == nil {
					var bytes uint64
					bytes, e = meter()
					if e == nil {
						done++
						e = publish(done, 24, bytes)
					}
				}
				if e != nil {
					outcome = e
					cancel()
					return
				}
				if row.Status == "reached" || row.Status == "unconfirmed" {
					accepted++
				}
			})
			if outcome != nil {
				return outcome
			}
			if err != nil {
				return err
			}
			if accepted != 24 {
				return errV65StagePartial
			}
			return nil
		})
		return e
	}
	return off, nil
}

// Low-volume phases still share the combined wire guard. Polls and in-stage
// progress readbacks are serialized; stop polling before the next phase.
func v65WatchLowVolume(ctx context.Context, check func() (uint64, error), run func(context.Context, func() (uint64, error)) error) (uint64, error) {
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	var mu sync.Mutex
	sample := func() (uint64, error) { mu.Lock(); defer mu.Unlock(); return check() }
	done := make(chan struct{})
	watch := make(chan error, 1)
	go func() {
		t := time.NewTicker(100 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-done:
				watch <- nil
				return
			case <-child.Done():
				watch <- nil
				return
			case <-t.C:
				if _, e := sample(); e != nil {
					cancel()
					watch <- e
					return
				}
			}
		}
	}()
	e := run(child, sample)
	close(done)
	watchErr := <-watch
	n, meterErr := sample()
	if watchErr != nil {
		return n, watchErr
	}
	if meterErr != nil {
		return n, meterErr
	}
	return n, e
}
