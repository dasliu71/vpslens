package main

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestHealthBatchConcurrentAndBounded(t *testing.T) {
	var active, maxSeen, n atomic.Int32
	b := healthBatch{measure: func(ctx context.Context, tgt HealthTarget) HealthSample {
		a := active.Add(1)
		defer active.Add(-1)
		for {
			prev := maxSeen.Load()
			if prev >= a || maxSeen.CompareAndSwap(prev, a) {
				break
			}
		}
		waitHealth(ctx, time.Millisecond)
		n.Add(1)
		return HealthSample{MS: number(5)}
	}}
	var mu sync.Mutex
	got := map[string]HealthMeasurement{}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var targets []HealthTarget
	for _, id := range []string{"a", "b", "c", "d", "e", "f"} {
		targets = append(targets, HealthTarget{ID: id})
	}
	b.run(ctx, targets, func(m HealthMeasurement) { mu.Lock(); defer mu.Unlock(); got[m.ID] = m })
	if n.Load() != 30 || maxSeen.Load() > 4 || len(got) != 6 {
		t.Fatal(n.Load(), maxSeen.Load(), got)
	}
	for _, m := range got {
		if m.Median == nil || *m.Median != 5 {
			t.Fatal(m)
		}
	}
}
func TestHealthBatchCancellationPreservesSamples(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b := healthBatch{measure: func(context.Context, HealthTarget) HealthSample { cancel(); return HealthSample{MS: number(4)} }}
	var m HealthMeasurement
	b.run(ctx, []HealthTarget{{ID: "a"}}, func(v HealthMeasurement) { m = v })
	if m.Status != "cancelled" || len(m.Attempts) != 1 || m.Attempts[0].MS == nil {
		t.Fatal(m)
	}
}

func TestReviewNationalAllTimeoutsVirtualClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		started := time.Now()
		var mu sync.Mutex
		var starts []time.Time
		var active int
		perTarget := map[string]time.Time{}
		var targets []HealthTarget
		for i := 0; i < 93; i++ {
			targets = append(targets, HealthTarget{ID: time.Duration(i).String()})
		}
		b := healthBatch{gap: healthGap, starts: healthStarts, measure: func(ctx context.Context, target HealthTarget) HealthSample {
			mu.Lock()
			now := time.Now()
			if last := perTarget[target.ID]; !last.IsZero() && now.Sub(last) < 3*time.Second {
				t.Error("same-target gap lost")
			}
			perTarget[target.ID] = now
			starts = append(starts, now)
			active++
			if active > 4 {
				t.Error("too many active")
			}
			mu.Unlock()
			waitHealth(ctx, 2*time.Second)
			mu.Lock()
			active--
			mu.Unlock()
			return HealthSample{Failure: "timeout"}
		}}
		done := 0
		b.run(ctx, targets, func(m HealthMeasurement) {
			if len(m.Attempts) == 5 {
				done++
			}
		})
		if len(starts) != 465 || done != 93 || time.Since(started) >= 5*time.Minute {
			t.Fatal(len(starts), done, time.Since(started))
		}
		for i := 4; i < len(starts); i++ {
			if starts[i].Sub(starts[i-4]) < time.Second {
				t.Fatal("rate exceeded", i)
			}
		}
		t.Logf("93 synthetic targets, 465 full timeouts: %s virtual elapsed", time.Since(started))
	})
}
