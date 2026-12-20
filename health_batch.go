package main

import (
	"context"
	"errors"
	"net"
	"net/netip"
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
	ten     bool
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

// Only a measurement occupies a slot. Completed attempts rejoin the tail
// of the queue after their own gap, without holding a worker while waiting.
func (b healthBatch) run(ctx context.Context, targets []HealthTarget, save func(HealthMeasurement)) {
	if len(targets) > 93 {
		return
	}
	type item struct {
		target HealthTarget
		row    HealthMeasurement
		ready  time.Time
	}
	type finished struct {
		i      int
		sample HealthSample
		at     time.Time
	}
	queue := make([]int, 0, len(targets))
	items := make([]item, len(targets))
	for i, t := range targets {
		items[i] = item{target: t, row: HealthMeasurement{ID: t.ID, Province: t.Province, Carrier: t.Carrier, Protocol: t.Protocol, Family: t.Family}}
		if b.ten {
			items[i].row.Planned = 10
		}
		queue = append(queue, i)
	}
	results := make(chan finished, healthParallel)
	var next time.Time
	active := 0
	for active > 0 || len(queue) > 0 {
		if ctx.Err() != nil {
			queue = nil
		}
		var timer *time.Timer
		var tick <-chan time.Time
		var cancelled <-chan struct{}
		if ctx.Err() == nil {
			cancelled = ctx.Done()
		}
		if active < healthParallel && len(queue) > 0 {
			when := queue[0]
			due := items[when].ready
			if due.Before(next) {
				due = next
			}
			if !time.Now().Before(due) && ctx.Err() == nil {
				queue = queue[1:]
				active++
				next = time.Now().Add(b.starts)
				go func(i int, t HealthTarget) { v := b.measure(ctx, t); results <- finished{i, v, time.Now()} }(when, items[when].target)
				continue
			}
			timer = time.NewTimer(time.Until(due))
			tick = timer.C
		}
		if active == 0 && len(queue) == 0 {
			break
		}
		select {
		case f := <-results:
			active--
			it := &items[f.i]
			it.row.Attempts = append(it.row.Attempts, f.sample)
			summarizeHealth(&it.row)
			save(it.row)
			if len(it.row.Attempts) < it.row.count() && ctx.Err() == nil {
				it.ready = f.at.Add(b.gap)
				queue = append(queue, f.i)
			}
		case <-tick:
		case <-cancelled:
		}
		if timer != nil {
			timer.Stop()
		}
	}
	for _, it := range items {
		if len(it.row.Attempts) < it.row.count() {
			it.row.Status = "cancelled"
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				it.row.Status = "timeout"
			}
			save(it.row)
		}
	}
}
