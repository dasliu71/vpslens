package main

import (
	"context"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRegionalPinAndTen(t *testing.T) {
	var calls atomic.Int32
	ctx := context.Background()
	got := pinRegional(ctx, "IPv4", func(_ context.Context, n, host string) ([]netip.Addr, error) {
		calls.Add(1)
		if n != "ip4" || !strings.HasSuffix(host, "-v4.ip.zstaticcdn.com.") {
			t.Error(host)
		}
		return []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("202.97.94.1")}, nil
	})
	if calls.Load() != 93 || len(got) != 1 || got[0].Carrier != "telecom" {
		t.Fatalf("pin count: %d, targets %v", calls.Load(), got)
	}
	b := healthBatch{ten: true, measure: func(context.Context, HealthTarget) HealthSample { return HealthSample{MS: number(10)} }}
	var m HealthMeasurement
	b.run(ctx, got, func(r HealthMeasurement) { m = r })
	if !m.Finished || m.ValidSamples != 10 || m.Median == nil || *m.Median != 10 {
		t.Fatal(m)
	}
	ctx2, cancel := context.WithCancel(ctx)
	cancel()
	paths := regionalRoutes(ctx2, regionalSlotsForTest(), "JX", nil)
	if len(paths) != 24 {
		t.Fatal(len(paths))
	}
	for _, p := range paths {
		if p.Status != "not-run" || p.Trace != nil {
			t.Fatal(p)
		}
	}
}
func regionalSlotsForTest() []HealthTarget {
	a := regionalSlots("IPv4")
	for i := range a {
		a[i].Address = "202.97.94.1"
	}
	return a
}
