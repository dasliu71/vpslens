package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"time"
)

// Narrow decoder for standalone NextTrace v1.7.7 JSON. A future caller must
// separately establish that one vetted executable was invoked with only the
// approved address, port and transport, with map/geolocation/rDNS disabled.
// JSON does not attest to the CLI flags or to the upstream license.
func v65NextTraceJSON(raw []byte, dest netip.Addr, protocol string) (v65RouteProbe, error) {
	var out v65RouteProbe
	invalid := errors.New("unverifiable nexttrace result")
	if !dest.Is4() || !publicIP(dest) || (protocol != "tcp" && protocol != "udp") || len(raw) == 0 || len(raw) > 1<<20 {
		return out, invalid
	}
	type hop struct {
		Success bool
		Address *struct {
			IP   string
			Zone string
		}
		TTL int
		RTT int64
	}
	var result struct {
		Hops       [][]hop
		StopReason *struct {
			Hop    int
			Reason string
		}
		TraceMapUrl string
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if d.Decode(&result) != nil || d.Decode(&struct{}{}) != io.EOF || len(result.Hops) == 0 ||
		len(result.Hops) > 64 || result.StopReason == nil || result.TraceMapUrl != "" ||
		(result.StopReason.Reason != "destination_reached" && result.StopReason.Reason != "unreachable" && result.StopReason.Reason != "max_hops") ||
		result.StopReason.Hop < 1 || result.StopReason.Hop > len(result.Hops) {
		return out, invalid
	}
	for idx, responses := range result.Hops {
		ttl := idx + 1
		if len(responses) > 8 {
			return v65RouteProbe{}, invalid
		}
		var found *Hop
		multiple := false
		for _, h := range responses {
			if !h.Success {
				continue
			}
			if h.TTL != ttl || ttl > result.StopReason.Hop || h.Address == nil || h.Address.Zone != "" || h.RTT <= 0 || h.RTT > int64(time.Minute) {
				return v65RouteProbe{}, invalid
			}
			addr, e := netip.ParseAddr(h.Address.IP)
			if e != nil || !addr.Is4() {
				return v65RouteProbe{}, invalid
			}
			ms := float64(h.RTT) / float64(time.Millisecond)
			if found == nil {
				found = &Hop{TTL: ttl, Address: addr.String(), MS: number(ms)}
			} else if found.Address != addr.String() {
				multiple = true
			}
		}
		// Existing reports have a single address per TTL. Do not splice a
		// fictitious path out of ambiguous branches or mark it reached.
		if found != nil && !multiple {
			out.Hops = append(out.Hops, *found)
		}
	}
	if len(out.Hops) == 0 {
		return v65RouteProbe{}, invalid
	}
	tail := out.Hops[len(out.Hops)-1]
	out.Attempted = true
	out.DestinationConfirmed = result.StopReason.Reason == "destination_reached" &&
		tail.TTL == result.StopReason.Hop && tail.Address == dest.String()
	if result.StopReason.Reason == "destination_reached" && !out.DestinationConfirmed {
		return v65RouteProbe{}, invalid
	}
	return out, nil
}
