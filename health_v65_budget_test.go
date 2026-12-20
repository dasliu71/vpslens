package main

import (
	"math"
	"testing"
)

func TestV65BidirectionalBudgetWarnsAndStopsWithHeadroom(t *testing.T) {
	g := newV65TrafficGate(v65Meter{100, 200}, v65TrialMax, 200_000_000)
	if used, warn, stop := g.observe(v65Meter{4_000_000_100, 4_000_000_200}); used != v65TrialWarn || !warn || stop {
		t.Fatal(used, warn, stop)
	}
	if used, _, stop := g.observe(v65Meter{5_000_000_100, 4_800_000_200}); used != 9_800_000_000 || !stop {
		t.Fatal(used, stop)
	}
	if _, _, stop := g.observe(v65Meter{1, 4_800_000_200}); !stop || g.Valid {
		t.Fatal("counter reset admitted")
	}
	g = newV65TrafficGate(v65Meter{}, v65TrialMax, 1)
	if _, _, stop := g.observe(v65Meter{math.MaxUint64, 10}); !stop || g.Valid {
		t.Fatal("overflow admitted")
	}
}
