package main

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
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
