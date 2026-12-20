package main

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestGeoAndBatch(t *testing.T) {
	if !inMainland(netip.MustParseAddr("114.114.114.114")) || inMainland(netip.MustParseAddr("8.8.8.8")) {
		t.Fatal("country ranges")
	}
	var prev []byte
	for i := 0; i < len(cnRanges); i += 32 {
		if string(prev) >= string(cnRanges[i:i+16]) {
			t.Fatal("unordered", i)
		}
		prev = cnRanges[i+16 : i+32]
	}
	q := qualityLabel([]Hop{{TTL: 1, Address: "8.8.8.8", AS: 54600}, {TTL: 2, Address: "114.114.114.114", AS: 4809}})
	if q.Transit != "AS54600" || q.Raw != "CN2GIA" {
		t.Fatal(q)
	}
	gt := qualityLabel([]Hop{{TTL: 1, Address: "114.114.114.114", AS: 4809}, {TTL: 2, Address: "202.97.0.1", AS: 4134}})
	if gt.Raw != "CN2GT" {
		t.Fatal(gt)
	}
	paths := []HealthPath{{Source: "live", Trace: &Trace{Quality: gt}}, {Source: "history", Trace: &Trace{Quality: q}}}
	applyQualityBatch(paths)
	if gt.Line != gt.Raw {
		t.Fatal("history influenced live")
	}
	paths[1].Source = "live"
	applyQualityBatch(paths)
	if gt.Line != "CN2GIA" || gt.Raw != "CN2GT" {
		t.Fatal(gt)
	}
	if qualityLabel([]Hop{{TTL: 2, Address: "59.43.1.0/24"}}).Raw == "NoData" {
		t.Fatal("missing prefix")
	}
}
func TestReuseFromManualRun(t *testing.T) {
	s := newServer(testDB(t), Config{Name: "fixture"})
	s.cfg.Returns = map[string]string{"test": "114.114.114.114"}
	s.admin = strings.Repeat("a", 40)
	at := time.Now().Unix() - 660
	tr := Trace{Label: "test", Family: "IPv4", At: at, Reached: true, Hops: []Hop{{TTL: 1, Address: "114.114.114.114"}}}
	if err := s.saveTrace("fixture", tr); err != nil {
		t.Fatal(err)
	}
	p := s.healthPaths(context.Background(), "reference", "IPv4", nil)
	if len(p) != 1 || p[0].Source != "history" || p[0].Trace.At != at || p[0].Trace.RouteKey != "" {
		t.Fatal(p)
	}
	s.cfg.Returns["test"] = "8.8.8.8"
	r := HealthRun{State: "running", Paths: s.healthPaths(context.Background(), "reference", "IPv4", nil)}
	settleHealthRun(&r)
	if r.State != "not-run" || r.Stats.Failed != 0 || r.Stats.Unexecuted != 1 {
		t.Fatal(r)
	}
}

func TestNearOriginTransit(t *testing.T) {
	fast, far, other := 2.0, 97.0, 102.0
	h := []Hop{{TTL: 2, Address: "114.114.114.0/24", AS: 4134, MS: &fast}, {TTL: 3, Address: "59.43.1.0/24", MS: &far}, {TTL: 4, Address: "59.43.2.0/24", MS: &other}}
	if q := qualityLabel(h); q.EntryTTL != 3 || q.Line != "CN2GIA" || !q.Approximate {
		t.Fatal(q)
	}
	for _, x := range []*float64{nil, &fast} {
		h[2].MS = x
		if q := qualityLabel(h); q.Line != "163" {
			t.Fatal(q)
		}
	}
	h[2].MS = &other
	h[2].TTL = 6
	if q := qualityLabel(h); q.Line != "163" {
		t.Fatal(q)
	}
}

func TestNearTransitChain(t *testing.T) {
	near, high := 1.1, 101.0
	h := []Hop{{TTL: 2, Address: "114.114.114.0/24", AS: 4134, MS: &near}, {TTL: 3, Address: "114.114.115.0/24", AS: 4134, MS: &near}, {TTL: 4, Address: "59.43.1.0/24", MS: &high}, {TTL: 5, Address: "59.43.2.0/24", MS: &high}, {TTL: 6, Address: "202.97.1.0/24", AS: 4134, MS: &high}}
	if q := qualityLabel(h); q.EntryTTL != 4 || q.Transit != "AS4134" || q.Line != "CN2GIA" {
		t.Fatal(q)
	}
	h[0].MS = &high
	if q := qualityLabel(h); q.Line != "163" {
		t.Fatal(q)
	}
	h[0].MS = &near
	h[0].TTL = 1
	if q := qualityLabel(h); q.Line != "163" {
		t.Fatal(q)
	}
}
