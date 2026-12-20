package main

import "math"

type v65Meter struct{ RX, TX uint64 }
type v65TrafficGate struct {
	Start, Previous v65Meter
	Limit, Reserved uint64
	Valid, Warned   bool
}

func newV65TrafficGate(start v65Meter, limit, reserved uint64) v65TrafficGate {
	return v65TrafficGate{Start: start, Previous: start, Limit: limit, Reserved: reserved, Valid: limit > 0 && limit <= v65TrialMax && reserved < limit}
}

// Wire counters include concurrent production traffic. Conservative accounting
// may stop early; a counter reset invalidates the whole run rather than
// resetting its budget. Reserve must cover traffic before the next stop check.
func (g *v65TrafficGate) observe(v v65Meter) (used uint64, warn, stop bool) {
	if !g.Valid || v.RX < g.Previous.RX || v.TX < g.Previous.TX {
		g.Valid = false
		return 0, false, true
	}
	g.Previous = v
	a, b := v.RX-g.Start.RX, v.TX-g.Start.TX
	if a > math.MaxUint64-b {
		g.Valid = false
		return 0, false, true
	}
	used = a + b
	threshold := v65TrialWarn
	if stopAt := g.Limit - g.Reserved; stopAt <= threshold {
		threshold = stopAt * 4 / 5
	}
	return used, used >= threshold, used >= g.Limit-g.Reserved
}

func (g *v65TrafficGate) warnOnce(used uint64, warning bool, notify func(uint64)) {
	if warning && !g.Warned && notify != nil {
		g.Warned = true
		notify(used)
	}
}
