package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"time"
)

func approvedHost(ctx context.Context, host, family string) netip.Addr {
	sub, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	network := "ip4"
	if family == "IPv6" {
		network = "ip6"
	}
	a, e := net.DefaultResolver.LookupNetIP(sub, network, host+".")
	if e != nil {
		return netip.Addr{}
	}
	for _, ip := range a {
		if publicIP(ip) && !ip.Is4In6() && ip.Zone() == "" && ip.Is4() == (family == "IPv4") {
			return ip
		}
	}
	return netip.Addr{}
}

func (s *server) publicChecks(ctx context.Context, family string, meta bool) []HealthExternalResult {
	var out []HealthExternalResult
	mark := func(k string) HealthExternalResult {
		return HealthExternalResult{Kind: k, Status: "unavailable", Family: family, Protocol: "HTTPS", MeasuredAt: time.Now().Unix()}
	}
	if meta {
		host := "api.ipify.org"
		if family == "IPv6" {
			host = "api6.ipify.org"
		}
		exit := HealthHTTPS{URL: "https://" + host + "/", Address: approvedHost(ctx, host, family)}
		r := mark("egress")
		var ip netip.Addr
		if c, u, e := exit.open(); e == nil {
			if a, e := healthEgress(ctx, c, u); e == nil && a.Is4() == (family == "IPv4") {
				ip = a
				r.Status = "success"
			}
		}
		out = append(out, r)
		bg := mark("bgp")
		if ip.IsValid() {
			p := HealthHTTPS{URL: "https://stat.ripe.net/data/network-info/data.json", Address: approvedHost(ctx, "stat.ripe.net", family)}
			if c, u, e := p.open(); e == nil {
				if b, e := lookupHealthBGP(ctx, c, u, ip); e == nil {
					bg.Status = "success"
					bg.BGP = &b
					as := fmt.Sprintf("AS%d", b.Origin)
					var info struct {
						Data struct {
							Holder          string
							NeighbourCounts struct{ Unique int } `json:"neighbour_counts"`
						}
					}
					for _, key := range []string{"as-overview", "asn-neighbours"} {
						var buf bytes.Buffer
						if _, e := healthHTTP(ctx, c, "GET", "https://stat.ripe.net/data/"+key+"/data.json?resource="+as, nil, 256<<10, &buf); e == nil {
							if json.Unmarshal(buf.Bytes(), &info) != nil {
								continue
							}
						}
					}
					if len(info.Data.Holder) <= 160 {
						bg.Holder = info.Data.Holder
					}
					bg.Neighbours = info.Data.NeighbourCounts.Unique
				}
			}
		}
		out = append(out, bg)
		st := mark("stun")
		st.Protocol = "UDP"
		addr := approvedHost(ctx, "stun.l.google.com", family)
		if addr.IsValid() {
			if a, e := healthSTUN(ctx, netip.AddrPortFrom(addr, 19302)); e == nil {
				st.Status = "success"
				st.Mapping = "mapped"
				if ip.IsValid() {
					if a.Addr() == ip {
						st.Mapping = "same-egress"
					} else {
						st.Mapping = "different-egress"
					}
				}
			}
		}
		out = append(out, st)
	}
	return out
}
