package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// Fixed service list, never populated from the browser. These are short
// application transfers, not a guarantee of port speed or carrier identity.
type speedSite struct{ ID, Region, Host string }

var publicSites = []speedSite{
	{"Nanjing", "CN · NJU", "speed.nju.edu.cn"},
	{"Tokyo", "JP", "librespeed.a573.net"},
	{"Singapore", "SG", "speedtest.dsgroupmedia.com"},
	{"Los Angeles", "US", "la.speedtest.clouvider.net"},
	{"New York", "US", "nyc.speedtest.clouvider.net"},
	{"London", "GB", "lon.speedtest.clouvider.net"},
	{"Frankfurt", "DE", "fra.speedtest.clouvider.net"},
}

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

func speedURLs(ctx context.Context, c *http.Client, site speedSite) (string, string, error) {
	root := "https://" + site.Host + "/"
	if site.ID != "Nanjing" {
		return root + "backend/garbage.php?ckSize=4", root + "backend/empty.php", nil
	}
	var b bytes.Buffer
	_, err := healthHTTP(ctx, c, "GET", root+"cli.json", nil, 16384, &b)
	if err != nil {
		return "", "", err
	}
	var list []struct{ Server, DLURL, ULURL string }
	if json.Unmarshal(b.Bytes(), &list) == nil {
		for _, s := range list {
			u, e := url.Parse(s.Server)
			if e != nil || u.Host != site.Host || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
				continue
			}
			path := strings.TrimRight(u.Path, "/") + "/"
			if path != "//" && path != "/" && path != "/backend/" {
				continue
			}
			if strings.Trim(path+s.DLURL, "/") == "backend/garbage.php" && strings.Trim(path+s.ULURL, "/") == "backend/empty.php" {
				return root + "backend/garbage.php?ckSize=4", root + "backend/empty.php", nil
			}
		}
	}
	return "", "", fmt.Errorf("unrecognized station contract")
}

func shortTransfer(ctx context.Context, client *http.Client, down, up string) (HealthBandwidth, error) {
	var b HealthBandwidth
	start := time.Now()
	n, e := healthHTTP(ctx, client, "GET", down, nil, 4<<20, io.Discard)
	b.DownloadMS = float64(time.Since(start).Microseconds()) / 1000
	if e != nil || n != 4<<20 {
		return b, fmt.Errorf("unexpected download")
	}
	b.DownloadBytes = n
	payload := make([]byte, 1<<20)
	rand.Read(payload)
	body := bytes.NewReader(payload)
	start = time.Now()
	_, e = healthHTTP(ctx, client, "POST", up, body, 128, io.Discard)
	b.UploadMS = float64(time.Since(start).Microseconds()) / 1000
	if e != nil || body.Len() != 0 {
		return b, fmt.Errorf("incomplete upload")
	}
	b.UploadBytes = 1 << 20
	return b, nil
}

func (s *server) publicChecks(ctx context.Context, family string, meta bool, sites []string) []HealthExternalResult {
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
	for _, id := range sites {
		for _, site := range publicSites {
			if id != site.ID || ctx.Err() != nil {
				continue
			}
			r := mark("bandwidth")
			r.Region = site.Region
			r.ID = id
			r.Protocol = "LibreSpeed HTTPS"
			p := HealthHTTPS{URL: "https://" + site.Host + "/", Address: approvedHost(ctx, site.Host, family)}
			if c, _, e := p.open(); e == nil {
				if down, up, e := speedURLs(ctx, c, site); e == nil {
					if !s.meter.reserveHealthBytes((5<<20)+129, s.cfg.HourlyMiB) {
						r.Status = "budget"
					} else {
						b, e := shortTransfer(ctx, c, down, up)
						if e == nil {
							r.Status = "success"
							r.Speed = &b
						} else {
							r.Status = "failed"
						}
					}
				}
			}
			out = append(out, r)
		}
	}
	return out
}
