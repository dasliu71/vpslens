package main

import (
	"context"
	"errors"
	"math"
	"net/netip"
	"slices"
	"strings"
	"time"
)

type v65RouteProbe struct {
	Attempted, DestinationConfirmed, EndpointOnly bool
	Hops                                          []Hop
}

type v65RouteAdapter interface {
	// Must run only the given transport, using the approved IPv4 and port.
	Trace(context.Context, netip.AddrPort, string) (v65RouteProbe, error)
}

type v65RouteResult struct {
	ID, Province, Carrier, Protocol, Status string
	Started                                 int64
	Trace                                   *Trace
}

// Legacy inventories declared the same explicitly approved port for both transports.
func (t v65Target) routePort(protocol string) uint16 {
	if protocol == "udp" && t.UDPPort != 0 {
		return t.UDPPort
	}
	return t.Port
}

func v65RouteTargets(priority string, inventory []v65Target) ([]v65Target, error) {
	regions := v65RegionsFor(priority, 4)
	if regions == nil {
		return nil, errors.New("invalid priority province")
	}
	targets := map[string]v65Target{}
	addrs := map[netip.Addr]bool{}
	ids := map[string]bool{}
	for _, t := range inventory {
		if t.Kind != "route" || !slices.Contains(regions, t.Province) || !slices.Contains(healthCarriers, t.Carrier) {
			continue
		}
		key := t.Province + "/" + t.Carrier
		if _, ok := targets[key]; ok || strings.TrimSpace(t.ID) == "" || ids[t.ID] || addrs[t.Address] || !t.Address.Is4() || !publicIP(t.Address) || t.Port == 0 ||
			strings.TrimSpace(t.OperatorEvidence) == "" || strings.TrimSpace(t.PermissionEvidence) == "" || t.CheckedAt.IsZero() ||
			!slices.Contains(t.Protocols, "tcp") || !slices.Contains(t.Protocols, "udp") {
			return nil, errors.New("unapproved or duplicate route target")
		}
		targets[key] = t
		ids[t.ID], addrs[t.Address] = true, true
	}
	out := make([]v65Target, 0, 12)
	for _, p := range regions {
		for _, c := range healthCarriers {
			t, ok := targets[p+"/"+c]
			if !ok {
				return nil, errors.New("route inventory lacks an approved slot")
			}
			out = append(out, t)
		}
	}
	return out, nil
}

func v65Routes(ctx context.Context, priority string, inventory []v65Target, runner v65RouteAdapter, onResult func(v65RouteResult)) ([]v65RouteResult, error) {
	return v65RoutesEvidence(ctx, priority, inventory, runner, nil, onResult)
}

func v65RoutesEvidence(ctx context.Context, priority string, inventory []v65Target, runner v65RouteAdapter, entrances []EntranceRecord, onResult func(v65RouteResult)) ([]v65RouteResult, error) {
	targets, e := v65RouteTargets(priority, inventory)
	if e != nil {
		return nil, e
	}
	if runner == nil {
		return nil, errors.New("no approved route adapter configured")
	}
	var rows []v65RouteResult
	for _, t := range targets {
		for _, proto := range []string{"tcp", "udp"} {
			row := v65RouteResult{ID: t.ID, Province: t.Province, Carrier: t.Carrier, Protocol: proto, Status: "not-run"}
			if ctx.Err() == nil {
				at := time.Now().Unix()
				call, cancel := context.WithTimeout(ctx, 25*time.Second)
				probe, err := runner.Trace(call, netip.AddrPortFrom(t.Address, t.routePort(proto)), proto)
				callErr := call.Err()
				cancel()
				row.Started = at
				row.Status = "tool-failed"
				switch {
				case ctx.Err() != nil:
					row.Status = "cancelled"
				case callErr != nil:
					row.Status = "tool-timeout"
				case err == nil && probe.Attempted:
					if trace := v65RouteEvidenceWithEntrances(t, at, probe, entrances); trace != nil {
						row.Trace = trace
						row.Status = "unconfirmed"
						if trace.Reached {
							row.Status = "reached"
							if probe.EndpointOnly {
								row.Status = "endpoint-only"
							}
						}
					} else {
						row.Status = "missing-evidence"
					}
				}
			}
			rows = append(rows, row)
			if onResult != nil {
				onResult(row)
			}
		}
	}
	return rows, ctx.Err()
}

// Derive network labels using the existing evidence engine, never adapter text.
// Return only ordered numeric hops with addresses masked. Endpoint confirmation
// additionally requires an actual last-hop answer from the pinned destination.
func v65RouteEvidence(t v65Target, when int64, result v65RouteProbe) *Trace {
	return v65RouteEvidenceWithEntrances(t, when, result, nil)
}

func v65RouteEvidenceWithEntrances(t v65Target, when int64, result v65RouteProbe, entrances []EntranceRecord) *Trace {
	trace := Trace{Family: "IPv4", At: when}
	last := 0
	for _, h := range result.Hops {
		if h.TTL <= last || h.TTL > 64 {
			return nil
		}
		last = h.TTL
		if h.Address == "" {
			continue
		}
		ip, err := netip.ParseAddr(h.Address)
		if err != nil || !ip.Is4() {
			return nil
		}
		var ms *float64
		if h.MS != nil && *h.MS >= 0 && *h.MS <= 60000 && !math.IsNaN(*h.MS) {
			ms = number(*h.MS)
		}
		trace.Hops = append(trace.Hops, Hop{TTL: h.TTL, Address: ip.String(), MS: ms})
	}
	if len(trace.Hops) == 0 {
		return nil
	}
	trace.Reached = result.DestinationConfirmed && trace.Hops[len(trace.Hops)-1].Address == t.Address.String()
	trace.identify()
	if trace.Visible == 0 {
		return nil
	}
	trace.Quality = qualityLabel(trace.Hops)
	observed := routeEvidence(trace, entrances)
	trace.Details = &observed
	trace.mask()
	return &trace
}
