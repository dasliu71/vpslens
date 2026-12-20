package main

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"syscall"
	"time"
)

const (
	healthAttempts = 5
	healthGap      = time.Second
	healthParallel = 4
	healthStarts   = 250 * time.Millisecond
)

type healthMeasurer func(context.Context, HealthTarget) HealthSample

func healthMeasure(ctx context.Context, target HealthTarget) HealthSample {
	a, err := netip.ParseAddr(target.Address)
	if err != nil || a.Zone() != "" || a.Is4In6() || !publicIP(a) {
		return HealthSample{Failure: "unapproved"}
	}
	switch target.Protocol {
	case "tcp":
		d := net.Dialer{}
		if target.Port < 1 || target.Port > 65535 {
			return HealthSample{Failure: "unapproved"}
		}
		return measureHealthTCP(ctx, netip.AddrPortFrom(a, uint16(target.Port)), d.DialContext)
	case "icmp":
		// echo uses the unprivileged OS ping socket and its own bounded timeout.
		if ctx.Err() != nil {
			return HealthSample{Failure: "cancelled"}
		}
		v, e := echo(a)
		switch {
		case e == nil && v != nil:
			return HealthSample{MS: v}
		case errors.Is(e, syscall.EACCES), errors.Is(e, syscall.EPERM):
			return HealthSample{Failure: "permission"}
		case e != nil:
			var ne net.Error
			if errors.As(e, &ne) && ne.Timeout() {
				return HealthSample{Failure: "timeout"}
			}
			return HealthSample{Failure: "unavailable"}
		default:
			return HealthSample{Failure: "timeout"}
		}
	}
	return HealthSample{Failure: "unapproved"}
}

type healthBatch struct {
	measure healthMeasurer
	// Timing can be reduced only by tests that inject a non-network measurer.
	gap, starts time.Duration
}

func newHealthBatch() healthBatch {
	return healthBatch{measure: healthMeasure, gap: healthGap, starts: healthStarts}
}

func waitHealth(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return ctx.Err() == nil
	}
}

// A shared start gate bounds bursts even when failures return immediately. A
// worker commits each attempt before starting another, so cancellation never
// rewrites already measured samples.
func (b healthBatch) run(ctx context.Context, targets []HealthTarget, save func(HealthMeasurement)) {
	if len(targets) > 93 {
		return
	}
	var startGuard sync.Mutex
	var next time.Time
	jobs := make(chan HealthTarget)
	var wg sync.WaitGroup
	worker := func() {
		defer wg.Done()
		for t := range jobs {
			m := HealthMeasurement{ID: t.ID, Province: t.Province, Carrier: t.Carrier, Protocol: t.Protocol, Family: t.Family}
			for i := 0; i < healthAttempts; i++ {
				if i > 0 && !waitHealth(ctx, b.gap) {
					break
				}
				startGuard.Lock()
				ready := waitHealth(ctx, time.Until(next))
				next = time.Now().Add(b.starts)
				startGuard.Unlock()
				if !ready || ctx.Err() != nil {
					break
				}
				m.Attempts = append(m.Attempts, b.measure(ctx, t))
				summarizeHealth(&m)
				save(m)
			}
			if len(m.Attempts) < healthAttempts {
				m.Status = "cancelled"
				if errors.Is(ctx.Err(), context.DeadlineExceeded) {
					m.Status = "timeout"
				}
				save(m)
			}
		}
	}
	for i := 0; i < min(healthParallel, len(targets)); i++ {
		wg.Add(1)
		go worker()
	}
	for _, t := range targets {
		jobs <- t
	}
	close(jobs)
	wg.Wait()
}
