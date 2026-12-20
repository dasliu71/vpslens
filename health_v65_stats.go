package main

import (
	"math"
	"sort"
)

// Exactly twenty attempts are needed for completion. Partial raw data remains
// inspectable; it does not turn into a ranked score when a run stops early.
type v65LatencyStats struct {
	Attempts, Valid, Missing                 int
	Median, Mean, P95, Min, Max, VariationMS *float64
	FailureRate                              *float64
	Complete, Comparable                     bool
}

func v65Summarize(samples []HealthSample) v65LatencyStats {
	out := v65LatencyStats{Attempts: len(samples)}
	if len(samples) > 20 {
		return out
	}
	out.Complete = len(samples) == 20
	var good []float64
	var total, variation float64
	var pairs int
	for i, a := range samples {
		if a.Failure == "cancelled" {
			out.Complete = false
		}
		if a.MS == nil || a.Failure != "" || math.IsNaN(*a.MS) || math.IsInf(*a.MS, 0) || *a.MS < 0 || *a.MS > 60000 {
			continue
		}
		v := *a.MS
		if i > 0 {
			b := samples[i-1]
			if b.MS != nil && b.Failure == "" && *b.MS >= 0 && *b.MS <= 60000 {
				variation += math.Abs(v - *b.MS)
				pairs++
			}
		}
		total += v
		good = append(good, v)
	}
	out.Valid = len(good)
	out.Missing = 20 - out.Attempts
	if len(samples) > 0 {
		out.FailureRate = number(100 * float64(len(samples)-out.Valid) / float64(len(samples)))
	}
	if out.Valid == 0 {
		return out
	}
	sort.Float64s(good)
	n := len(good)
	out.Min, out.Max = number(good[0]), number(good[n-1])
	out.Mean = number(total / float64(n))
	out.Median = number((good[(n-1)/2] + good[n/2]) / 2)
	out.P95 = number(good[int(math.Ceil(.95*float64(n)))-1])
	if pairs > 0 {
		out.VariationMS = number(variation / float64(pairs))
	}
	out.Comparable = out.Complete && n >= 11
	return out
}
