package main

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

const regionalVersion = "regional-2026-12-v1"

// Build only first-party catalog slots. User input cannot supply a DNS name,
// IP, URL or port. A configured operator catalog always takes precedence.
func regionalSlots(family string) []HealthTarget {
	if family != "IPv4" && family != "IPv6" {
		return nil
	}
	var slots []HealthTarget
	for _, pr := range healthRegions {
		for i, network := range healthCarriers {
			id := strings.ToLower(pr) + "-" + []string{"ct", "cu", "cm"}[i] + "-" + family[2:]
			slots = append(slots, HealthTarget{Province: pr, Carrier: network, Family: family, ID: id, Alias: id, Port: 80, Protocol: "tcp", Source: "www.zstaticcdn.com"})
		}
	}
	return slots
}

type resolverFn func(context.Context, string, string) ([]netip.Addr, error)

func pinRegional(ctx context.Context, family string, resolve resolverFn) []HealthTarget {
	ctx, done := context.WithTimeout(ctx, 7*time.Second)
	defer done()
	network := "ip4"
	if family == "IPv6" {
		network = "ip6"
	}
	slots := regionalSlots(family)
	var wg sync.WaitGroup
	for worker := 0; worker < 6; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := worker; i < len(slots) && ctx.Err() == nil; i += 6 {
				t := &slots[i]
				sub, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
				addrs, e := resolve(sub, network, t.ID+".ip.zstaticcdn.com.")
				cancel()
				if e != nil {
					continue
				}
				for _, a := range addrs {
					if a.Is4In6() || a.Zone() != "" || !publicIP(a) || a.Is4() != (family == "IPv4") || !inMainland(a) {
						continue
					}
					// Do not count an unrelated carrier or a duplicate DNS fallback as coverage.
					n := lookup(a)
					if !carrierMatches(t.Carrier, n) {
						continue
					}
					t.Address = a.String()
					break
				}
			}
		}()
	}
	wg.Wait()
	seen := map[string]bool{}
	return slices.DeleteFunc(slots, func(t HealthTarget) bool {
		if t.Address == "" || seen[t.Address] {
			return true
		}
		seen[t.Address] = true
		return false
	})
}

func carrierMatches(network string, n uint32) bool {
	switch network {
	case "telecom":
		return slices.Contains([]uint32{4134, 4809, 4812, 4813, 4816, 17638, 23650, 23724, 134756, 139201}, n)
	case "unicom":
		return slices.Contains([]uint32{4837, 9929, 4808, 17621, 17622, 17816, 10099}, n)
	case "mobile":
		return n == 9808 || n >= 56040 && n <= 56048 || n == 24400 || n == 24445 || n == 24444 || n == 38019 || n == 58453 || n == 58807
	}
	return false
}

// TCP connect with a per-hop TTL. No raw socket or shell. On kernels without
// TCP extended errors intermediate hops remain empty, never copied from UDP.
func tcpHop(ctx context.Context, ip netip.Addr, ttl int) (Hop, bool, error) {
	return tcpPortHop(ctx, netip.AddrPortFrom(ip, 80), ttl)
}

func tcpPortHop(ctx context.Context, target netip.AddrPort, ttl int) (Hop, bool, error) {
	h := Hop{TTL: ttl}
	ip := target.Addr()
	family, level, opt, errs := unix.AF_INET, unix.IPPROTO_IP, unix.IP_TTL, unix.IP_RECVERR
	var dst unix.Sockaddr
	if ip.Is4() {
		dst = &unix.SockaddrInet4{Addr: ip.As4(), Port: int(target.Port())}
	} else {
		family, level, opt, errs = unix.AF_INET6, unix.IPPROTO_IPV6, unix.IPV6_UNICAST_HOPS, unix.IPV6_RECVERR
		dst = &unix.SockaddrInet6{Addr: ip.As16(), Port: int(target.Port())}
	}
	fd, e := unix.Socket(family, unix.SOCK_STREAM|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, unix.IPPROTO_TCP)
	if e != nil {
		return h, false, e
	}
	defer unix.Close(fd)
	if e = unix.SetsockoptInt(fd, level, opt, ttl); e != nil {
		return h, false, e
	}
	if e = unix.SetsockoptInt(fd, level, errs, 1); e != nil {
		return h, false, e
	}
	start := time.Now()
	e = unix.Connect(fd, dst)
	if e == unix.EINPROGRESS {
		p := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLOUT | unix.POLLERR}}
		for ctx.Err() == nil && time.Since(start) < 780*time.Millisecond {
			n, err := unix.Poll(p, 80)
			if err == unix.EINTR {
				continue
			}
			if err != nil {
				return h, false, err
			}
			if n == 0 {
				continue
			}
			r, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_ERROR)
			if err != nil {
				return h, false, err
			}
			if r == 0 && p[0].Revents&unix.POLLOUT != 0 {
				e = nil
			} else {
				e = unix.Errno(r)
			}
			break
		}
	}
	if e == nil {
		if _, pe := unix.Getpeername(fd); pe != nil {
			return h, false, pe
		}
		h.Address = ip.String()
		h.MS = number(float64(time.Since(start)) / 1e6)
		return h, true, nil
	}
	if e == unix.EPERM || e == unix.EACCES || e == unix.ENETUNREACH {
		return h, false, e
	}
	buf := make([]byte, 512)
	_, n, _, _, err := unix.Recvmsg(fd, nil, buf, unix.MSG_ERRQUEUE|unix.MSG_DONTWAIT)
	if err == nil {
		cs, _ := unix.ParseSocketControlMessage(buf[:n])
		for _, c := range cs {
			if int(c.Header.Level) != level || int(c.Header.Type) != errs {
				continue
			}
			var a netip.Addr
			d := c.Data
			if ip.Is4() && len(d) >= 24 && d[4] == unix.SO_EE_ORIGIN_ICMP && d[5] == 11 {
				a, _ = netip.AddrFromSlice(d[20:24])
			}
			if ip.Is6() && len(d) >= 40 && d[4] == unix.SO_EE_ORIGIN_ICMP6 && d[5] == 3 {
				a, _ = netip.AddrFromSlice(d[24:40])
			}
			if a.IsValid() && publicIP(a) {
				h.Address = a.String()
				h.MS = number(float64(time.Since(start)) / 1e6)
			}
		}
	}
	return h, false, nil
}

func regionalRoutes(ctx context.Context, targets []HealthTarget, region string, records []EntranceRecord) []HealthPath {
	var out []HealthPath
	var selected []HealthTarget
	for _, pr := range []string{"BJ", "SH", "GD", region} {
		for _, carrier := range healthCarriers {
			for _, t := range targets {
				if t.Province != pr || t.Carrier != carrier || t.Protocol != "tcp" || t.Port != 80 {
					continue
				}
				a, err := netip.ParseAddr(t.Address)
				if err != nil || !publicIP(a) {
					continue
				}
				for _, method := range []string{"TCP", "UDP"} {
					out = append(out, HealthPath{ID: pr + " " + carrier + " " + method, Mode: "matrix", Status: "not-run"})
					selected = append(selected, t)
				}
				break
			}
		}
	}
	var wg sync.WaitGroup
	for worker := 0; worker < 3; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := worker; i < len(out) && ctx.Err() == nil; i += 3 {
				h := &out[i]
				a := netip.MustParseAddr(selected[i].Address)
				t := Trace{Label: h.ID, Family: selected[i].Family, At: time.Now().Unix()}
				protocol := "TCP"
				if i%2 == 1 {
					protocol = "UDP"
					t = trace(ctx, h.ID, a)
				} else {
					for ttl := 1; ttl <= 32 && ctx.Err() == nil; ttl++ {
						hop, reached, err := tcpHop(ctx, a, ttl)
						if err != nil {
							t.Error = "TCP diagnostic unavailable"
							break
						}
						t.Hops = append(t.Hops, hop)
						if reached {
							t.Reached = true
							break
						}
						if !waitHealth(ctx, 55*time.Millisecond) {
							break
						}
					}
				}
				if ctx.Err() != nil {
					break
				}
				t.identify()
				t.Quality = qualityLabel(t.Hops)
				ev := routeEvidence(t, records)
				t.Details = &ev
				t.EvidenceSnapshot = routeEvidenceSnapshot
				t.Attempts = []RouteAttempt{routeAttempt(protocol, t)}
				t.mask()
				h.Source = "live"
				h.Status = healthPathVerdict(&t)
				h.Trace = &t
			}
		}()
	}
	wg.Wait()
	return out
}

func pinPublicDirectory(ctx context.Context, family string) []HealthTarget {
	return pinRegional(ctx, family, net.DefaultResolver.LookupNetIP)
}
