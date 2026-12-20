package main

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"
)

type v65FakeRoute func(context.Context, netip.AddrPort, string) (v65RouteProbe, error)

func (f v65FakeRoute) Trace(c context.Context, a netip.AddrPort, p string) (v65RouteProbe, error) {
	return f(c, a, p)
}

func TestV65RouteMatrixKeepsTCPUDPSeparateAndMasks(t *testing.T) {
	var targets []v65Target
	for _, old := range v65SixRegionFixture() {
		if old.Province == "ZJ" || old.Province == "SC" {
			continue
		}
		old.Kind = "route"
		old.UDPPort = 33494
		old.Protocols = []string{"tcp", "udp"}
		targets = append(targets, old)
	}
	calls := 0
	fake := v65FakeRoute(func(_ context.Context, a netip.AddrPort, proto string) (v65RouteProbe, error) {
		calls++
		if proto == "tcp" && a.Port() != 443 || proto == "udp" && a.Port() != 33494 {
			t.Fatalf("wrong protocol-specific port: %s %d", proto, a.Port())
		}
		hop := Hop{TTL: 1, Address: "59.43.2.12", Carrier: "raw tool text", MS: number(2)}
		if proto == "tcp" {
			return v65RouteProbe{Attempted: true, DestinationConfirmed: true, Hops: []Hop{hop, {TTL: 2, Address: a.Addr().String(), MS: number(3)}}}, nil
		}
		switch calls {
		case 2:
			return v65RouteProbe{Attempted: true}, nil
		case 4:
			return v65RouteProbe{}, errors.New("raw tool error")
		}
		return v65RouteProbe{Attempted: true, Hops: []Hop{hop}}, nil
	})
	rows, e := v65Routes(context.Background(), "JX", targets, fake, nil)
	if e != nil || len(rows) != 24 || calls != 24 || rows[0].Status != "reached" ||
		rows[1].Status != "missing-evidence" || rows[3].Status != "tool-failed" || rows[5].Status != "unconfirmed" {
		t.Fatalf("matrix did not retain protocol statuses: count=%d, len=%d, err=%v", calls, len(rows), e)
	}
	if rows[5].Trace.Hops[0].Address != "59.43.2.0/24" || rows[5].Trace.Hops[0].Carrier == "raw tool text" || rows[5].Trace.Reached {
		t.Errorf("unsafe or incorrect evidence: %+v", rows[5].Trace)
	}
	trace := v65RouteEvidence(targets[0], time.Now().Unix(), v65RouteProbe{Attempted: true, DestinationConfirmed: true, Hops: []Hop{{TTL: 1, Address: "59.43.2.12"}}})
	if trace == nil || trace.Reached {
		t.Error("false endpoint confirmation accepted")
	}
}

func TestV65RouteProtocolPortChangeBreaksComparison(t *testing.T) {
	target := v65Target{ID: "fixture", Kind: "route", Port: 80}
	legacy := v65PlanFingerprint("JX", []v65Target{target}, nil)
	target.UDPPort = 33494
	if target.routePort("tcp") != 80 || target.routePort("udp") != 33494 ||
		legacy == v65PlanFingerprint("JX", []v65Target{target}, nil) {
		t.Fatal("protocol-specific port change was invisible to comparison")
	}
}
