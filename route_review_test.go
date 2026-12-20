package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestRouteSummaryBoundaries(t *testing.T) {
	for _, c := range []struct {
		addr     string
		asn      uint32
		expected string
	}{
		{"202.97.80.0/24", 4134, "CN2? → 163"}, {"202.97.170.0/24", 4837, "CN2?"}, {"219.158.90.0/24", 4837, "CN2? → AS4837"}, {"219.158.90.0/24", 0, "CN2?"},
	} {
		tr := Trace{Hops: []Hop{{TTL: 1, Address: "59.43.1.0/24"}, {TTL: 2, Address: c.addr, AS: c.asn}}}
		tr.summarize()
		if tr.Segment != c.expected || tr.Conflict || tr.signature() != "" {
			t.Fatal(tr)
		}
	}
}
func TestCorrelateTCP(t *testing.T) {
	s := newServer(testDB(t), Config{Name: "local", Options: Options{Returns: map[string]string{"route": "192.0.2.1"}}, Targets: map[string]string{"probe": "192.0.2.1:443"}})
	s.nodes["local"] = Node{Checked: 100, Probes: Values{"tcp/probe": number(10)}}
	tr := Trace{Label: "route", At: 120}
	s.correlateTCP("local", &tr)
	if tr.TCPAt != 100 || tr.TCPMS == nil || *tr.TCPMS != 10 {
		t.Fatal(tr)
	}
	for _, target := range []string{"192.0.2.2:443", "example.com:443"} {
		s.cfg.Targets["probe"] = target
		s.correlateTCP("local", &tr)
		if tr.TCPMS != nil || tr.TCPAt != 0 {
			t.Fatal(tr)
		}
	}
	s.cfg.Targets["probe"] = "192.0.2.1:443"
	tr.At = 201
	s.correlateTCP("local", &tr)
	if tr.TCPMS != nil {
		t.Fatal("stale result")
	}
}

func TestRouteTiming(t *testing.T) {
	noon := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for _, delta := range []time.Duration{-time.Second, 0, time.Hour, 2 * time.Hour, 23 * time.Hour} {
		next := nextRoute(noon.Add(delta))
		if next.UTC().Hour() != 13 || !next.After(noon.Add(delta)) || next.Sub(noon.Add(delta)) > 24*time.Hour {
			t.Fatal(next)
		}
	}
	db := testDB(t)
	c := Config{Name: "local", Options: Options{Returns: map[string]string{}}}
	s := newServer(db, c)
	s.firstRoutes()
	if s.ctx.running.Load() {
		t.Fatal("no targets")
	}
	c.Returns["demo"] = "192.0.2.1"
	s.firstRoutes()
	if !s.ctx.running.Load() || s.ctx.trigger() {
		t.Fatal("missing or duplicate startup check")
	}
	tr := Trace{At: time.Now().Unix(), Label: "demo", Family: "IPv4", Hops: []Hop{}}
	if err := s.saveTrace("local", tr); err != nil {
		t.Fatal(err)
	}
	s = newServer(db, c)
	s.firstRoutes()
	if s.ctx.running.Load() {
		t.Fatal("unexpected restart check")
	}
	req := authenticated(t, s, "http://localhost/api/routes?node=local")
	req.Method = "POST"
	req.Header.Set("X-VPSLens", "1")
	for _, want := range []int{202, 409, 202} {
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%d want %d", w.Code, want)
		}
		if want == 409 {
			<-s.ctx.request
			s.ctx.running.Store(false)
		}
	}
	s = newServer(db, c)
	c.Returns["new"] = "192.0.2.2"
	s.firstRoutes()
	if !s.ctx.running.Load() {
		t.Fatal("new label")
	}
}
func TestNoStitch(t *testing.T) {
	udp := Trace{At: 100, Label: "demo", Family: "IPv4", Hops: []Hop{{TTL: 1, Address: "192.0.2.1"}}}
	alt := Trace{At: 130, Label: "demo", Family: "IPv4", Hops: []Hop{{TTL: 1, Address: "192.0.2.2"}}, Reached: true}
	result := chooseRoute(udp, alt)
	if !result.valid(131) || result.At != 100 || result.method() != "ICMP" || len(result.Hops) != 1 || result.Hops[0].Address != "192.0.2.2" {
		t.Fatal(result)
	}
	alt.Reached = false
	alt.Error = "disabled"
	result = chooseRoute(udp, alt)
	if result.Reached || result.Alternate != "icmp-unavailable" || result.Hops[0].Address != "192.0.2.1" {
		t.Fatal(result)
	}
	result.Alternate = "icmp-reached"
	if result.valid(131) {
		t.Fatal("inconsistent method")
	}
}
func TestDailyRouteHistory(t *testing.T) {
	s := newServer(testDB(t), Config{Name: "local"})
	start := (time.Now().Unix()+28800)/86400*86400 - 28800
	for _, stamp := range []int64{start - 30*86400, start - 86400, start - 1, start} {
		if err := s.saveTrace("local", Trace{At: stamp, Label: "demo", Family: "IPv4", Hops: []Hop{{TTL: 1}}}); err != nil {
			t.Fatal(err)
		}
	}
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, authenticated(t, s, "http://localhost/api/routes?node=local&history=demo"))
	var out []Trace
	if json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out) != 2 || out[1].At != start-1 || len(out[0].Hops) != 0 {
		t.Fatal(w.Body.String())
	}
}
func TestPingTraceLoopback(t *testing.T) {
	dst := netip.MustParseAddr("127.0.0.1")
	if v, e := echo(dst); e != nil || v == nil {
		t.Skip("ping socket unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	tr := traceMethod(ctx, "test", dst, true)
	if !tr.Reached || len(tr.Hops) != 1 {
		t.Fatal(tr)
	}
}
