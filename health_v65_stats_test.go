package main

import "testing"

func TestV65LatencyFiveFieldsAndIncompleteResults(t *testing.T) {
	var a []HealthSample
	for i := 1; i <= 20; i++ {
		a = append(a, HealthSample{MS: number(float64(i))})
	}
	r := v65Summarize(a)
	if !r.Complete || !r.Comparable || r.Valid != 20 || *r.Median != 10.5 || *r.Mean != 10.5 || *r.P95 != 19 || *r.Min != 1 || *r.Max != 20 || *r.VariationMS != 1 {
		t.Fatal(r)
	}
	p := v65Summarize(a[:5])
	if p.Complete || p.Comparable || p.Missing != 15 {
		t.Fatal(p)
	}
	a[19] = HealthSample{Failure: "cancelled"}
	p = v65Summarize(a)
	if p.Complete || p.Comparable || p.Valid != 19 || *p.FailureRate != 5 {
		t.Fatal(p)
	}
}
