//go:build linux

package main

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestV65NativeRoutesKeepTCPPortSeparateAndRequireIntermediateEvidence(t *testing.T) {
	targets := v65WorkflowInventory()
	for i := range targets {
		if targets[i].Kind == "route" {
			targets[i].UDPPort = 33494
		}
	}
	r, e := newV65NativeRoutes(targets, "JX")
	if e != nil {
		t.Fatal(e)
	}
	selected, e := v65RouteTargets("JX", targets)
	if e != nil {
		t.Fatal(e)
	}
	target := selected[0]
	dest := netip.AddrPortFrom(target.Address, target.Port)
	calls := 0
	r.tcp = func(_ context.Context, endpoint netip.AddrPort, ttl int) (Hop, bool, error) {
		calls++
		if endpoint != dest {
			t.Fatalf("unexpected pinned TCP destination: %v", endpoint)
		}
		return Hop{TTL: ttl, Address: dest.Addr().String()}, true, nil
	}
	r.udp = func(context.Context, netip.AddrPort, int) (v65RouteProbe, error) {
		t.Fatal("UDP used from a TCP probe")
		return v65RouteProbe{}, nil
	}
	if _, e := r.Trace(context.Background(), dest, "udp"); e == nil || calls != 0 {
		t.Fatalf("accepted TCP port for UDP: %v", e)
	}
	if _, e := r.Trace(context.Background(), netip.AddrPortFrom(dest.Addr(), 33494), "tcp"); e == nil || calls != 0 {
		t.Fatalf("accepted UDP port for TCP: %v", e)
	}
	if _, e := r.Trace(context.Background(), netip.MustParseAddrPort("127.0.0.1:80"), "tcp"); e == nil || calls != 0 {
		t.Fatalf("accepted arbitrary target: %v", e)
	}
	probe, e := r.Trace(context.Background(), dest, "tcp")
	if e != nil || !probe.EndpointOnly || !probe.DestinationConfirmed || calls != 1 {
		t.Fatalf("unverified intermediate evidence reported as route: %+v %v", probe, e)
	}
	route := v65RouteEvidence(target, time.Now().Unix(), probe)
	out, e := v65SafeRoute(v65RouteResult{Province: target.Province, Carrier: target.Carrier, Protocol: "tcp", Status: "endpoint-only", Trace: route})
	if e != nil || !out.Route.Reached || out.Route.Backbone != "" || out.Route.Access != "" {
		t.Fatalf("endpoint-only report is misleading: %+v %v", out.Route, e)
	}
	r.tcp = func(_ context.Context, endpoint netip.AddrPort, ttl int) (Hop, bool, error) {
		if ttl == 1 {
			return Hop{TTL: 1, Address: "1.1.1.1"}, false, nil
		}
		return Hop{TTL: ttl, Address: endpoint.Addr().String()}, true, nil
	}
	probe, e = r.Trace(context.Background(), dest, "tcp")
	if e != nil || probe.EndpointOnly || len(probe.Hops) != 2 {
		t.Fatalf("genuine intermediate evidence lost: %+v %v", probe, e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := r.Trace(ctx, dest, "tcp"); e != context.Canceled {
		t.Fatalf("cancellation not respected: %v", e)
	}
}

// This socket test sends exactly one TCP connect to an ephemeral local
// listener; it does not establish support for WAN intermediate hop errors.
func TestTCPPortHopConfirmsOnlyEstablishedLoopback(t *testing.T) {
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer ln.Close()
	dst := netip.MustParseAddrPort(ln.Addr().String())
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	hop, reached, e := tcpPortHop(ctx, dst, 1)
	if e != nil || !reached || hop.Address != "127.0.0.1" {
		t.Fatalf("explicit port connect not proven: %+v %v %v", hop, reached, e)
	}
}
