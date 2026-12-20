package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// An operator approves the HTTPS URL and a specific endpoint address locally.
// TLS still verifies the URL hostname. Proxies and redirects are not used.
type HealthHTTPS struct {
	URL     string
	Address netip.Addr
}

func (p HealthHTTPS) validate() error {
	u, e := url.Parse(p.URL)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || len(p.URL) > 512 ||
		p.Address.Zone() != "" || p.Address.Is4In6() || !publicIP(p.Address) {
		return errors.New("invalid approved HTTPS endpoint")
	}
	return nil
}

func (p HealthHTTPS) open() (*http.Client, string, error) {
	if e := p.validate(); e != nil {
		return nil, "", e
	}
	u, _ := url.Parse(p.URL)
	port := u.Port()
	if port == "" {
		port = "443"
	}
	n, e := strconv.ParseUint(port, 10, 16)
	if e != nil || n == 0 {
		return nil, "", errors.New("invalid endpoint port")
	}
	dest := netip.AddrPortFrom(p.Address, uint16(n)).String()
	d := net.Dialer{Timeout: 2 * time.Second}
	t := &http.Transport{DisableCompression: true, DisableKeepAlives: true, TLSHandshakeTimeout: 3 * time.Second, ResponseHeaderTimeout: 3 * time.Second, MaxResponseHeaderBytes: 8192,
		DialContext: func(ctx context.Context, network, asked string) (net.Conn, error) {
			if !strings.EqualFold(asked, net.JoinHostPort(u.Hostname(), port)) {
				return nil, errors.New("HTTPS endpoint changed")
			}
			return d.DialContext(ctx, network, dest)
		}}
	c := &http.Client{Transport: t, Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return c, p.URL, nil
}

func healthHTTP(ctx context.Context, c *http.Client, method, endpoint string, body io.Reader, limit int64, dst io.Writer) (int64, error) {
	r, e := http.NewRequestWithContext(ctx, method, endpoint, body)
	if e != nil {
		return 0, errors.New("invalid HTTPS request")
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/octet-stream")
	}
	resp, e := c.Do(r)
	if e != nil {
		return 0, errors.New("HTTPS request failed or timed out")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, errors.New("HTTPS endpoint rejected request")
	}
	n, e := io.Copy(dst, io.LimitReader(resp.Body, limit+1))
	if e != nil || n > limit {
		return n, errors.New("unexpected HTTPS response size")
	}
	return n, nil
}

type HealthBGP struct {
	Origin uint32
	Prefix string
}

// RIPEstat network-info format. Return only a masked prefix and unambiguous
// origin. Registration and peering are intentionally not inferred.
func lookupHealthBGP(ctx context.Context, c *http.Client, endpoint string, addr netip.Addr) (HealthBGP, error) {
	var out HealthBGP
	if !publicIP(addr) {
		return out, errors.New("invalid public address")
	}
	u, e := url.Parse(endpoint)
	if e != nil {
		return out, errors.New("invalid BGP endpoint")
	}
	q := u.Query()
	q.Set("resource", addr.String())
	u.RawQuery = q.Encode()
	var b bytes.Buffer
	if _, e = healthHTTP(ctx, c, http.MethodGet, u.String(), nil, 16384, &b); e != nil {
		return out, e
	}
	var response struct {
		Data struct {
			Prefix string
			ASNs   []json.Number
		}
	}
	dec := json.NewDecoder(&b)
	dec.UseNumber()
	if e = dec.Decode(&response); e != nil || len(response.Data.ASNs) != 1 {
		return out, errors.New("ambiguous BGP origin")
	}
	as, e := strconv.ParseUint(response.Data.ASNs[0].String(), 10, 32)
	p, pe := netip.ParsePrefix(response.Data.Prefix)
	if e != nil || as == 0 || pe != nil || !p.Contains(addr) {
		return out, errors.New("unverified BGP result")
	}
	bits := min(24, p.Bits())
	if addr.Is6() {
		bits = min(48, p.Bits())
	}
	return HealthBGP{Origin: uint32(as), Prefix: netip.PrefixFrom(addr, bits).Masked().String()}, nil
}

func healthEgress(ctx context.Context, c *http.Client, endpoint string) (netip.Addr, error) {
	var b bytes.Buffer
	if _, e := healthHTTP(ctx, c, http.MethodGet, endpoint, nil, 128, &b); e != nil {
		return netip.Addr{}, e
	}
	ip, e := netip.ParseAddr(strings.TrimSpace(b.String()))
	if e != nil || !publicIP(ip) || ip.Zone() != "" {
		return netip.Addr{}, errors.New("unverified egress address")
	}
	return ip.Unmap(), nil
}

const stunCookie = 0x2112A442

func healthSTUN(ctx context.Context, to netip.AddrPort) (netip.AddrPort, error) {
	if !publicIP(to.Addr()) || to.Addr().Zone() != "" || to.Port() == 0 {
		return netip.AddrPort{}, errors.New("unapproved STUN destination")
	}
	d := net.Dialer{Timeout: 2 * time.Second}
	conn, e := d.DialContext(ctx, "udp", to.String())
	if e != nil {
		return netip.AddrPort{}, errors.New("STUN connection unavailable")
	}
	defer conn.Close()
	finish := context.AfterFunc(ctx, func() { conn.Close() })
	defer finish()
	conn.SetDeadline(time.Now().Add(2 * time.Second))
	req := make([]byte, 20)
	binary.BigEndian.PutUint16(req, 1)
	binary.BigEndian.PutUint32(req[4:], stunCookie)
	if _, e = rand.Read(req[8:]); e != nil {
		return netip.AddrPort{}, e
	}
	if _, e = conn.Write(req); e != nil {
		return netip.AddrPort{}, errors.New("STUN request unavailable")
	}
	var data [1500]byte
	n, e := conn.Read(data[:])
	if e != nil {
		return netip.AddrPort{}, errors.New("STUN response unavailable")
	}
	return parseHealthSTUN(req, data[:n])
}

func parseHealthSTUN(req, msg []byte) (netip.AddrPort, error) {
	bad := errors.New("invalid or missing STUN mapping")
	if len(req) != 20 || len(msg) < 20 || binary.BigEndian.Uint16(msg) != 0x0101 || !bytes.Equal(req[4:20], msg[4:20]) || int(binary.BigEndian.Uint16(msg[2:])) != len(msg)-20 {
		return netip.AddrPort{}, bad
	}
	for i := 20; i+4 <= len(msg); {
		typ, n := binary.BigEndian.Uint16(msg[i:]), int(binary.BigEndian.Uint16(msg[i+2:]))
		if i+4+n > len(msg) {
			break
		}
		b := msg[i+4 : i+4+n]
		i += 4 + (n+3)&^3
		if typ != 0x20 || n < 4 || b[0] != 0 {
			continue
		}
		length := 0
		if b[1] == 1 && n == 8 {
			length = 4
		}
		if b[1] == 2 && n == 20 {
			length = 16
		}
		if length == 0 {
			return netip.AddrPort{}, bad
		}
		x := make([]byte, length)
		for j := range x {
			x[j] = b[4+j] ^ req[4+j]
		}
		a, ok := netip.AddrFromSlice(x)
		port := binary.BigEndian.Uint16(b[2:]) ^ (stunCookie >> 16)
		if !ok || !publicIP(a) || port == 0 {
			return netip.AddrPort{}, bad
		}
		return netip.AddrPortFrom(a, port), nil
	}
	return netip.AddrPort{}, bad
}

type HealthBandwidth struct {
	DownloadBytes, UploadBytes int64
	DownloadMS, UploadMS       float64
}

func measureHealthBandwidth(ctx context.Context, c *http.Client, endpoint string) (HealthBandwidth, error) {
	var out HealthBandwidth
	start := time.Now()
	n, e := healthHTTP(ctx, c, http.MethodGet, endpoint, nil, 4<<20, io.Discard)
	out.DownloadBytes = n
	out.DownloadMS = float64(time.Since(start).Microseconds()) / 1000
	if e != nil || n != 4<<20 {
		return out, errors.New("download did not return 4 MiB")
	}
	start = time.Now()
	upload := bytes.NewReader(make([]byte, 1<<20))
	var receipt bytes.Buffer
	_, e = healthHTTP(ctx, c, http.MethodPost, endpoint, upload, 128, &receipt)
	out.UploadBytes = int64(upload.Size()) - int64(upload.Len())
	out.UploadMS = float64(time.Since(start).Microseconds()) / 1000
	if e != nil || out.UploadBytes != 1<<20 || strings.TrimSpace(receipt.String()) != "1048576" {
		return out, errors.New("upload receipt did not confirm 1 MiB")
	}
	return out, nil
}

type HealthServices struct {
	Egress    *HealthHTTPS
	BGP       *HealthHTTPS
	STUN      *netip.AddrPort
	Bandwidth []HealthSpeedEndpoint
}
type HealthSpeedEndpoint struct {
	ID, Region string
	Endpoint   HealthHTTPS
}
type HealthExternalResult struct {
	Holder                   string `json:",omitempty"`
	Neighbours               int    `json:",omitempty"`
	Mapping                  string `json:",omitempty"`
	Kind, ID, Region, Status string
	BGP                      *HealthBGP `json:",omitempty"`
	Family, Protocol         string
	MeasuredAt               int64            `json:",omitempty"`
	Speed                    *HealthBandwidth `json:",omitempty"`
}

func (v HealthServices) validate() error {
	if len(v.Bandwidth) > 3 {
		return errors.New("too many external bandwidth endpoints")
	}
	if v.BGP != nil && v.Egress == nil {
		return errors.New("BGP requires approved egress endpoint")
	}
	for _, x := range []*HealthHTTPS{v.BGP, v.Egress} {
		if x != nil {
			if e := x.validate(); e != nil {
				return e
			}
		}
	}
	if v.STUN != nil && (!publicIP(v.STUN.Addr()) || v.STUN.Port() == 0 || v.STUN.Addr().Zone() != "") {
		return errors.New("invalid approved STUN endpoint")
	}
	seen := map[string]bool{}
	for _, b := range v.Bandwidth {
		if !label.MatchString(b.ID) || seen[b.ID] || (b.Region != "domestic" && b.Region != "international") {
			return errors.New("invalid bandwidth endpoint label or region")
		}
		if e := b.Endpoint.validate(); e != nil {
			return e
		}
		seen[b.ID] = true
	}
	return nil
}

func (m *meter) reserveHealthBytes(total int64, limitMiB int) bool {
	now := time.Now().Unix()
	m.mu.Lock()
	defer m.mu.Unlock()
	if now >= m.reset {
		m.reset = now + 3600
		m.used = 0
		m.requests = 0
	}
	if limitMiB == 0 {
		limitMiB = 128
	}
	if total <= 0 || m.used+total > int64(limitMiB)<<20 || m.requests >= 600 {
		return false
	}
	m.used += total
	m.requests++
	return true
}

func (s *server) healthExternal(ctx context.Context, query bool, speeds []string) []HealthExternalResult {
	if s.cfg.HealthServices == nil {
		return nil
	}
	cfg := s.cfg.HealthServices
	var out []HealthExternalResult
	mark := func(kind string) HealthExternalResult {
		return HealthExternalResult{Kind: kind, Status: "unavailable", Protocol: "HTTPS", MeasuredAt: time.Now().Unix()}
	}
	if query && cfg.Egress != nil {
		r := mark("egress")
		var a netip.Addr
		if c, url, e := cfg.Egress.open(); e == nil {
			if ip, e := healthEgress(ctx, c, url); e == nil {
				a = ip
				r.Status = "success"
				r.Family = "IPv4"
				if a.Is6() {
					r.Family = "IPv6"
				}
			}
		}
		out = append(out, r)
		if cfg.BGP != nil {
			r := mark("bgp")
			if a.IsValid() {
				if c, url, e := cfg.BGP.open(); e == nil {
					if b, e := lookupHealthBGP(ctx, c, url, a); e == nil {
						r.Status = "success"
						r.BGP = &b
					}
				}
			}
			out = append(out, r)
		}
	}
	if query && cfg.STUN != nil {
		r := mark("stun")
		r.Protocol = "UDP"
		if a, e := healthSTUN(ctx, *cfg.STUN); e == nil {
			r.Status = "success"
			r.Family = "IPv4"
			bits := 24
			if a.Addr().Is6() {
				r.Family = "IPv6"
				bits = 48
			}
			r.Mapping = netip.PrefixFrom(a.Addr(), bits).Masked().String()
		}
		out = append(out, r)
	}
	selected := map[string]bool{}
	for _, id := range speeds {
		selected[id] = true
	}
	for _, v := range cfg.Bandwidth {
		if !selected[v.ID] || ctx.Err() != nil {
			continue
		}
		r := mark("bandwidth")
		r.ID, r.Region = v.ID, v.Region
		if !s.meter.reserveHealthBytes((5<<20)+129, s.cfg.HourlyMiB) {
			r.Status = "budget"
			out = append(out, r)
			continue
		}
		if c, url, e := v.Endpoint.open(); e == nil {
			b, e := measureHealthBandwidth(ctx, c, url)
			r.Speed = &b
			if e == nil {
				r.Status = "success"
			}
		}
		out = append(out, r)
	}
	return out
}
