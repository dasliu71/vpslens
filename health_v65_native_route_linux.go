//go:build linux

package main

import (
	"context"
	"net/netip"
	"time"
)

const v65NativeEngine = "linux-native-v1"

type v65NativeRoutes struct {
	approved map[v65TraceEndpoint]bool
	tcp      func(context.Context, netip.AddrPort, int) (Hop, bool, error)
	udp      func(context.Context, netip.AddrPort, int) (v65RouteProbe, error)
}

func newV65NativeRoutes(targets []v65Target, region string) (*v65NativeRoutes, error) {
	pinned, e := v65RouteTargets(region, targets)
	if e != nil {
		return nil, e
	}
	approved := make(map[v65TraceEndpoint]bool, len(pinned)*2)
	for _, target := range pinned {
		for _, protocol := range []string{"tcp", "udp"} {
			approved[v65TraceEndpoint{netip.AddrPortFrom(target.Address, target.routePort(protocol)), protocol}] = true
		}
	}
	return &v65NativeRoutes{approved: approved, tcp: tcpPortHop, udp: v65UDPErrorQueue}, nil
}

func (r *v65NativeRoutes) Trace(ctx context.Context, dst netip.AddrPort, method string) (v65RouteProbe, error) {
	var out v65RouteProbe
	if r == nil || ctx == nil || !dst.Addr().Is4() || !publicIP(dst.Addr()) || dst.Port() == 0 ||
		!r.approved[v65TraceEndpoint{dst, method}] {
		return out, errV65Approval
	}
	if e := ctx.Err(); e != nil {
		return out, e
	}
	if method == "udp" && r.udp != nil {
		return r.udp(ctx, dst, 24)
	}
	if method != "tcp" || r.tcp == nil {
		return out, errV65Approval
	}
	intermediate := false
	for ttl := 1; ttl <= 24; ttl++ {
		if e := ctx.Err(); e != nil {
			return out, e
		}
		h, endpoint, e := r.tcp(ctx, dst, ttl)
		if e != nil {
			return out, e
		}
		out.Attempted = true
		out.Hops = append(out.Hops, h)
		if endpoint && h.Address == dst.Addr().String() {
			out.DestinationConfirmed = true
			out.EndpointOnly = !intermediate
			break
		}
		if h.Address != "" && h.Address != dst.Addr().String() {
			intermediate = true
		}
		if ttl != 24 && !waitHealth(ctx, 55*time.Millisecond) {
			return out, ctx.Err()
		}
	}
	return out, nil
}
