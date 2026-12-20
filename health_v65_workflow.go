package main

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"
)

var errV65WorkflowNotReady = errors.New("full check needs an approved inventory and verified traffic meter")
var errV65TrialStop = errors.New("full check stopped: wire budget or meter")

const v65MinGlobalReserve uint64 = 64 << 20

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
	speed          v65ThroughputAdapter
	limits         v65TransferLimits
}

func (w v65Workflow) prepare() ([5]v65JobStage, error) {
	var off [5]v65JobStage
	if w.meter == nil || w.basic == nil || w.routes == nil || w.speed == nil || w.warning == nil ||
		w.reserve < v65MinGlobalReserve || w.reserve >= w.plan.Budget || len(w.plan.readiness(w.priority)) != 0 {
		return off, errV65WorkflowNotReady
	}
	if _, e := v65LatencyTargets(w.priority, w.plan.Targets); e != nil {
		return off, errV65WorkflowNotReady
	}
	if _, e := v65RouteTargets(w.priority, w.plan.Targets); e != nil {
		return off, errV65WorkflowNotReady
	}
	var bands [2][]v65Target
	estimator, ok := w.speed.(v65WireReservation)
	if !ok {
		return off, errV65WorkflowNotReady
	}
	remaining := w.plan.Budget - w.reserve
	distinct := map[string]bool{}
	w.plan.Targets = slices.Clone(w.plan.Targets)
	for i, t := range w.plan.Targets {
		t.Protocols = slices.Clone(t.Protocols)
		w.plan.Targets[i] = t
		if t.Kind != "domestic" && t.Kind != "international" {
			continue
		}
		addr := t.Address.String()
		if distinct[addr] {
			return off, errV65WorkflowNotReady
		}
		distinct[addr] = true
		n, e := estimator.wireReservation(t, w.limits)
		if e != nil || n == 0 || n > remaining/2 {
			return off, errV65WorkflowNotReady
		}
		remaining -= 2 * n
		if t.Kind == "domestic" {
			bands[0] = append(bands[0], t)
		} else {
			bands[1] = append(bands[1], t)
		}
	}
	if len(bands[0]) > 10 || len(bands[1]) > 12 {
		return off, errV65WorkflowNotReady
	}
	var gate v65TrafficGate
	use := func() (uint64, error) {
		current, e := w.meter()
		if e != nil {
			gate.Valid = false
			return 0, errV65TrialStop
		}
		n, warn, stop := gate.observe(current)
		gate.warnOnce(n, warn, w.warning)
		if !gate.Valid || stop {
			return n, errV65TrialStop
		}
		return n, nil
	}
	off[0].Run = func(ctx context.Context, publish v65JobProgress, save v65SaveEvidence) error {
		start, e := w.meter()
		if e != nil {
			return errV65TrialStop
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
	for k, targets := range bands {
		off[k+3].Run = func(ctx context.Context, publish v65JobProgress, save v65SaveEvidence) error {
			used, e := use()
			if e != nil {
				return e
			}
			if k == 0 && w.plan.DomesticOptional && len(targets) == 0 {
				// The one work item is recording the omission, not a
				// throughput sample. The report names it distinctly.
				if e = save(v65Evidence{Stage: 4, Slot: "domestic-unavailable", Speed: &v65PublicSpeed{Status: "domestic-unavailable"}}); e != nil {
					return e
				}
				if e = publish(1, 1, used); e != nil {
					return e
				}
				return errV65StagePartial
			}
			if e = publish(0, len(targets), used); e != nil {
				return e
			}
			seen := map[string]int{}
			carriers := map[string]int{}
			for i, target := range targets {
				if e = ctx.Err(); e != nil {
					return e
				}
				carrier := ""
				if k == 0 {
					carrier = target.Carrier
				}
				// Keep the configured slot order. Every backup is separately
				// approved and reserved before starting the job.
				goal := 8
				if k == 0 {
					goal = 2
				}
				seen[carrier]++
				backup := seen[carrier] > goal
				if carriers[carrier] >= goal {
					bytes, e := use()
					if e != nil {
						return e
					}
					if e = publish(i+1, len(targets), bytes); e != nil {
						return e
					}
					continue
				}
				row := v65MeasureThroughput(ctx, target, w.limits, &gate, w.meter, w.warning, w.speed)
				entry, e := v65SafeThroughput(k+4, i+1, carrier, row)
				if e == nil {
					entry.Speed.Backup = backup
					e = save(entry)
				}
				if e != nil {
					return e
				}
				bytes, meterErr := use()
				if e = publish(i+1, len(targets), bytes); e != nil {
					return e
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if meterErr != nil || row.Status == "traffic-budget" || row.Status == "traffic-meter-unavailable" {
					return errV65TrialStop
				}
				if row.Status == "complete" && row.Upload != nil && row.Download != nil {
					carriers[carrier]++
				}
			}
			if k == 0 {
				for _, carrier := range healthCarriers {
					if carriers[carrier] < 2 {
						return errV65StagePartial
					}
				}
			} else if carriers[""] < 8 {
				return errV65StagePartial
			}
			return nil
		}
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
