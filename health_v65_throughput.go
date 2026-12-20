package main

import (
	"context"
	"errors"
	"time"
)

// v65ThroughputAdapter deliberately receives an approved record, not URL or
// tool arguments from the UI. Results contain only numeric evidence.
type v65ThroughputAdapter interface {
	Measure(context.Context, v65Target, v65Direction, v65TransferLimits) (v65TransferSample, error)
}

type v65WireReservation interface {
	// Worst-case site wire budget per direction, including overhead and warmup.
	wireReservation(v65Target, v65TransferLimits) (uint64, error)
}

var errV65SiteCap = errors.New("site wire or payload budget reached")
var errV65SiteMeter = errors.New("site wire meter unavailable")
var errV65Warmup = errors.New("bounded warm-up failed")
var errV65Sample = errors.New("effective sample failed")

type v65Direction uint8

const (
	v65Upload v65Direction = iota + 1
	v65Download
)

type v65TransferLimits struct {
	MaxPayload  uint64
	MinPayload  uint64
	MinDuration time.Duration
	Timeout     time.Duration
}

type v65TransferSample struct {
	Direction       v65Direction
	ReceivedBytes   uint64
	Duration        time.Duration
	Connections     int
	Retransmissions *uint64
	IPerf           *v65IPerfEvidence `json:",omitempty"`
}

func (s v65TransferSample) Mbps() float64 {
	if s.Duration <= 0 {
		return 0
	}
	return float64(s.ReceivedBytes) * 8 / s.Duration.Seconds() / 1e6
}

type v65ThroughputResult struct {
	Upload, Download *v65TransferSample
	Status           string
	FailureReason    string
	// Whole interface delta, including partial attempts and concurrent traffic.
	ObservedWireBytes uint64
	WireReliable      bool
}

func v65IPerfFailureReason(err error) string {
	switch {
	case errors.Is(err, errV65IPerfBusy):
		return "server-busy"
	case errors.Is(err, errV65IPerfReset):
		return "connection-reset"
	case errors.Is(err, errV65IPerfConnect):
		return "connect-failed"
	case errors.Is(err, errV65IPerfPeer):
		return "tool-reported-error"
	case errors.Is(err, errV65IPerfMetadata):
		return "result-metadata-mismatch"
	case errors.Is(err, errV65IPerfSample):
		return "sample-counters-invalid"
	case errors.Is(err, errV65IPerfJSON):
		return "result-json-invalid"
	default:
		return "tool-result-unavailable"
	}
}

// v65MeasureThroughput is serial and preserves a successful first direction
// when the second fails. The wire gate runs before and during each direction;
// the adapter must honor cancellation and enforce its own payload bound.
func v65MeasureThroughput(ctx context.Context, t v65Target, lim v65TransferLimits, gate *v65TrafficGate, meter func() (v65Meter, error), warn func(uint64), adapter v65ThroughputAdapter) v65ThroughputResult {
	out := v65ThroughputResult{Status: "not-approved"}
	if !t.bandwidthApproved() || adapter == nil || lim.MinPayload == 0 || lim.MinPayload > lim.MaxPayload ||
		lim.MinDuration <= 0 || lim.Timeout <= lim.MinDuration || lim.Timeout > time.Minute {
		return out
	}
	if gate == nil || !gate.Valid || meter == nil {
		out.Status = "traffic-meter-unavailable"
		return out
	}
	required := lim.MaxPayload
	if v, ok := adapter.(v65WireReservation); ok {
		n, e := v.wireReservation(t, lim)
		if e != nil || n < required {
			return out
		}
		required = n
	}
	var baselineSet bool
	var baseline uint64
	readWire := func() (used uint64, warning, stop bool) {
		current, err := meter()
		if err != nil {
			gate.Valid = false
			out.WireReliable = false
			return 0, false, true
		}
		used, warning, stop = gate.observe(current)
		if !gate.Valid {
			out.WireReliable = false
			return used, warning, true
		}
		if !baselineSet {
			baseline, baselineSet = used, true
		}
		out.ObservedWireBytes = used - baseline
		out.WireReliable = true
		return used, warning, stop
	}
	for _, direction := range []v65Direction{v65Upload, v65Download} {
		if ctx.Err() != nil {
			out.Status = "cancelled"
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				out.Status = "timeout"
			}
			return out
		}
		run, cancel := context.WithTimeout(ctx, lim.Timeout)
		check := func(reservePayload bool) string {
			used, warning, stop := readWire()
			if !gate.Valid {
				return "traffic-meter-unavailable"
			}
			gate.warnOnce(used, warning, warn)
			if stop || reservePayload && required > gate.Limit-gate.Reserved-used {
				return "traffic-budget"
			}
			return ""
		}
		if out.Status = check(true); out.Status != "" {
			cancel()
			return out
		}
		done := make(chan struct{})
		watch := make(chan string, 1)
		go func() {
			ticker := time.NewTicker(100 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-done:
					watch <- ""
					return
				case <-run.Done():
					watch <- ""
					return
				case <-ticker.C:
					if reason := check(false); reason != "" {
						cancel()
						watch <- reason
						return
					}
				}
			}
		}()
		s, err := adapter.Measure(run, t, direction, lim)
		close(done)
		stop := <-watch
		runErr := run.Err()
		cancel()
		// Always observe after process exit, including a budget-stop signal.
		// Bounded reads may already be in flight on a cooperating peer.
		used, warning, stopped := readWire()
		if !gate.Valid {
			out.Status = "traffic-meter-unavailable"
			return out
		}
		gate.warnOnce(used, warning, warn)
		if stop != "" {
			out.Status = stop
			return out
		}
		switch {
		case stopped:
			out.Status = "traffic-budget"
		case errors.Is(err, errV65SiteCap):
			out.Status = "site-budget"
		case errors.Is(err, errV65SiteMeter):
			out.WireReliable = false
			gate.Valid = false
			out.Status = "traffic-meter-unavailable"
		case errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled):
			out.Status = "cancelled"
		case errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(runErr, context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded):
			out.Status = "timeout"
		case errors.Is(err, errV65Warmup):
			out.Status = "warmup-failed"
			out.FailureReason = v65IPerfFailureReason(err)
		case errors.Is(err, errV65Sample):
			out.Status = "sample-failed"
			out.FailureReason = v65IPerfFailureReason(err)
		case err != nil:
			out.Status = "measurement-failed"
		case s.Direction != direction || s.ReceivedBytes < lim.MinPayload || s.ReceivedBytes > lim.MaxPayload ||
			s.Duration < lim.MinDuration || s.Duration > lim.Timeout || s.Connections < 1:
			out.Status = "invalid-sample"
		default:
			if direction == v65Upload {
				out.Upload = &s
			} else {
				out.Download = &s
			}
			continue
		}
		return out
	}
	out.Status = "complete"
	return out
}
