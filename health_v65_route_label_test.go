package main

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
)

func TestV65PublicRouteKeepsDailyRouteInference(t *testing.T) {
	target := v65Target{Address: netip.MustParseAddr("114.114.114.114")}
	raw := v65RouteProbe{Attempted: true, Hops: []Hop{
		{TTL: 1, Address: "8.8.8.8", Carrier: "untrusted metadata"},
		{TTL: 2, Address: "59.43.2.12", MS: number(140)},
		{TTL: 3, Address: "59.43.3.13", MS: number(142)},
	}}
	daily := Trace{Hops: append([]Hop(nil), raw.Hops...)}
	daily.identify()
	want := qualityLabel(daily.Hops)
	trace := v65RouteEvidence(target, 123, raw)
	row := v65RouteResult{Province: "JX", Carrier: "telecom", Protocol: "udp", Status: "unconfirmed", Started: 123, Trace: trace}
	got, err := v65SafeRoute(row)
	if err != nil || got.Route.Quality == nil || *got.Route.Quality != *want || got.Route.Quality.Raw != "CN2GIA" {
		t.Fatalf("report did not preserve daily inference: %+v, want %+v, err %v", got.Route, want, err)
	}
	if got.Route.Reached || got.Route.Status != "unconfirmed" || got.Route.Protocol != "udp" {
		t.Fatalf("inference changed endpoint status or protocol: %+v", got.Route)
	}
	blob, err := json.Marshal(got)
	if err != nil || strings.Contains(string(blob), "59.43.") || strings.Contains(string(blob), "untrusted metadata") {
		t.Fatalf("report not redacted: %s, %v", blob, err)
	}
	var reloaded v65Evidence
	if err := json.Unmarshal(blob, &reloaded); err != nil || reloaded.Route.Quality == nil || *reloaded.Route.Quality != *want {
		t.Fatalf("route label did not round-trip: %+v, %v", reloaded.Route, err)
	}

	row.Status, row.Protocol = "endpoint-only", "tcp"
	if endpoint, err := v65SafeRoute(row); err != nil || endpoint.Route.Quality != nil {
		t.Fatalf("endpoint-only result gained a line label: %+v, %v", endpoint.Route, err)
	}

	reloaded = v65Evidence{}
	if err := json.Unmarshal([]byte(`{"Route":{"Status":"unconfirmed","Backbone":"CN2 clues"}}`), &reloaded); err != nil ||
		reloaded.Route.Quality != nil || reloaded.Route.Backbone != "CN2 clues" {
		t.Fatalf("old report no longer reads without inventing an inference: %+v, %v", reloaded.Route, err)
	}
}
