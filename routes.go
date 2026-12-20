package main

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
	"golang.org/x/sys/unix"
)

//go:embed asn.bin
var table []byte

func lookup(ip netip.Addr) uint32 {
	if !ip.IsValid() {
		return 0
	}
	var key [16]byte
	if ip.Is4() {
		copy(key[12:], ip.AsSlice())
	} else {
		key = ip.As16()
	}
	num := func(b []byte) int { return int(binary.BigEndian.Uint32(b)) }
	n := num(table)
	i := sort.Search(n, func(i int) bool { return bytes.Compare(table[4+i*24:20+i*24], key[:]) > 0 }) - 1
	if i < 0 {
		return 0
	}
	b := table[4+i*24:]
	start := 4 + 24*n + num(b[16:])
	z, e := zlib.NewReader(bytes.NewReader(table[start : start+num(b[20:])]))
	if e != nil {
		return 0
	}
	defer z.Close()
	data, e := io.ReadAll(z)
	if e != nil {
		return 0
	}
	j := sort.Search(len(data)/36, func(i int) bool { return bytes.Compare(data[i*36:i*36+16], key[:]) > 0 }) - 1
	if j < 0 {
		return 0
	}
	rec := data[j*36:]
	if bytes.Compare(rec[16:32], key[:]) < 0 {
		return 0
	}
	return binary.BigEndian.Uint32(rec[32:])
}

var carriers = map[uint32]string{4134: "电信 AS4134", 4809: "电信 CN2", 23764: "电信 CTGNet", 4837: "联通 4837", 9929: "联通 9929", 9808: "移动 CMNET", 58453: "移动 CMI", 58807: "移动 CMIN2", 10099: "联通国际", 6939: "HE", 174: "Cogent", 2914: "NTT", 3491: "PCCW", 3257: "GTT", 1299: "Arelion", 3356: "Lumen"}

type Hop struct {
	TTL      int
	Address  string
	AS       uint32
	Carrier  string
	Evidence string
	MS       *float64
}
type Trace struct {
	Quality *QualityLabel `json:",omitempty"`
	// Only the selected method owns Hops. Never splice two routes.
	Alternate        string               `json:",omitempty"`
	Details          *RouteEvidence       `json:",omitempty"`
	EvidenceSnapshot int                  `json:",omitempty"`
	Reinterpretation *RouteInterpretation `json:",omitempty"`
	LegacyEvidence   *RouteProvenance     `json:",omitempty"`
	Attempts         []RouteAttempt       `json:",omitempty"`
	RouteKey         string               `json:"_routeKey,omitempty"`

	TCPAt int64    `json:",omitempty"`
	TCPMS *float64 `json:",omitempty"`

	Label, Family    string
	At               int64
	Reached          bool
	Hops             []Hop
	Error            string
	Path, Confidence string
	Segment          string
	Visible, Repeat  int
	Tail             string
	CN2Prefixes      int
	Conflict         bool
}

func (t *Trace) identify()         { t.classify(false) }
func (t *Trace) identifyReported() { t.classify(true) }
func (t *Trace) classify(agent bool) {
	for i := range t.Hops {
		h := &t.Hops[i]
		ip, e := netip.ParseAddr(h.Address)
		if e != nil || !publicIP(ip) {
			h.AS = 0
			h.Address = ""
		} else if !agent {
			h.AS = lookup(ip)
		}
	}
	t.summarize()
}

// An ASN describes an address, not a transit contract. Keep the access network
// in the hop list but never infer transit from the destination itself.
var routeHints = []struct {
	prefix netip.Prefix
	as     uint32
	name   string
}{
	{netip.MustParsePrefix("59.43.0.0/16"), 4809, "CN2"},
	{netip.MustParsePrefix("202.97.0.0/19"), 4134, "163"},
	{netip.MustParsePrefix("219.158.0.0/19"), 4837, "AS4837"},
	{netip.MustParsePrefix("218.105.0.0/16"), 9929, "AS9929"},
	{netip.MustParsePrefix("223.120.128.0/17"), 58807, "CMIN2"},
}

func (t *Trace) summarize() {
	var names, segments []string
	t.Visible = 0
	t.Tail, t.Conflict = "", false
	prefixes := map[netip.Prefix]bool{}
	t.Repeat = 0
	add := func(dst *[]string, k string) {
		if k != "" && (len(*dst) == 0 || (*dst)[len(*dst)-1] != k) {
			*dst = append(*dst, k)
		}
	}
	for i := range t.Hops {
		h := &t.Hops[i]
		h.Carrier, h.Evidence = "", ""
		ip, e := netip.ParseAddr(h.Address)
		if e != nil {
			if p, err := netip.ParsePrefix(h.Address); err == nil {
				ip = p.Addr()
			}
		}
		if !ip.IsValid() || !publicIP(ip) {
			h.AS = 0
			h.Address = ""
			continue
		}
		t.Visible++
		h.Carrier = carriers[h.AS]
		if h.Carrier == "" && h.AS != 0 {
			h.Carrier = fmt.Sprintf("AS%d", h.AS)
		}
		// Track a downstream carrier separately. Never turn a target or an
		// ordinary access ASN into a backbone segment.
		switch h.AS {
		case 4134, 4837, 9808:
			t.Tail = h.Carrier
		}
		if i == len(t.Hops)-1 && t.Reached {
			continue
		}
		add(&names, h.Carrier)
		seg := ""
		for _, r := range routeHints {
			if !r.prefix.Contains(ip) {
				continue
			}
			if r.as == 4809 && (h.AS == 0 || h.AS == r.as) {
				prefixes[netip.PrefixFrom(ip, 24).Masked()] = true
			}
			switch h.AS {
			case r.as:
				seg = r.name
				h.Evidence = r.name + " · ASN + CIDR"
			case 0:
				h.Evidence = r.name + " · CIDR"
				if r.as == 4809 {
					seg = "CN2?"
				}
			default:
				t.Conflict = true
				h.Evidence = r.name + " · ASN ≠ CIDR"
			}
			break
		}
		// Broader ranges are shared across networks. Require the expected
		// origin as well, and ignore unrelated allocations in the same /16.
		if h.Evidence == "" && ip.Is4() {
			octets := ip.As4()
			switch {
			case octets[0] == 202 && octets[1] == 97 && h.AS == 4134:
				seg = "163"
			case octets[0] == 219 && octets[1] == 158 && h.AS == 4837:
				seg = "AS4837"
			}
			if seg != "" {
				h.Evidence = seg + " · ASN + CIDR"
			}
		}
		if h.Evidence == "" {
			switch h.AS {
			case 4809, 9929, 58807, 58453, 10099, 23764:
				seg = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(h.Carrier, "电信 "), "移动 "), "联通 ")
				h.Evidence = seg + " · ASN"
			}
		}
		if seg != "" {
			t.Tail = ""
		}
		// Adjacent prefix-only and ASN-confirmed CN2 hops are one visible segment.
		if len(segments) > 0 && strings.TrimSuffix(segments[len(segments)-1], "?") == "CN2" && strings.TrimSuffix(seg, "?") == "CN2" {
			if seg == "CN2" {
				segments[len(segments)-1] = seg
			}
			continue
		}
		add(&segments, seg)
	}
	t.CN2Prefixes = len(prefixes)
	t.Path = strings.Join(names, " → ")
	if t.Path == "" {
		t.Path = "未知"
	}
	t.Segment = strings.Join(segments, " → ")
	t.Confidence = "不足"
	if t.Segment != "" || len(names) > 0 {
		t.Confidence = "有限"
	}
}
func (t Trace) signature() string {
	if !t.Reached || t.Conflict || t.Error != "" || t.Segment == "" || strings.Contains(t.Segment, "?") {
		return ""
	}
	return t.Family + " " + t.Segment
}
func repeats(out []Trace) {
	counts := map[string]int{}
	latest := map[string]int{}
	for i, t := range out {
		k := t.Family + "/" + t.Label
		if counts[k] == 0 {
			latest[k] = i
		}
		first := &out[latest[k]]
		if counts[k] < 3 && first.Repeat == counts[k] && !t.Conflict && !first.Conflict && t.Reached && first.Reached && t.Error == "" && first.Error == "" && t.Segment != "" && first.method() == t.method() && first.Segment == t.Segment {
			first.Repeat++
		}
		counts[k]++
	}
}
func echo(ip netip.Addr) (*float64, error) {
	network, bind, proto := "udp4", "0.0.0.0", 1
	var kind, reply icmp.Type = ipv4.ICMPTypeEcho, ipv4.ICMPTypeEchoReply
	if ip.Is6() {
		network, bind, proto = "udp6", "::", 58
		kind, reply = ipv6.ICMPTypeEchoRequest, ipv6.ICMPTypeEchoReply
	}
	c, e := icmp.ListenPacket(network, bind)
	if e != nil {
		return nil, e
	}
	defer c.Close()
	payload := make([]byte, 16)
	rand.Read(payload)
	msg := icmp.Message{Type: kind, Body: &icmp.Echo{Seq: 1, Data: payload}}
	data, e := msg.Marshal(nil)
	if e != nil {
		return nil, e
	}
	start := time.Now()
	c.SetDeadline(start.Add(2 * time.Second))
	if _, e = c.WriteTo(data, &net.UDPAddr{IP: net.IP(ip.AsSlice())}); e != nil {
		return nil, e
	}
	buf := make([]byte, 2048)
	for {
		n, peer, e := c.ReadFrom(buf)
		if e != nil {
			if er, ok := e.(net.Error); ok && er.Timeout() {
				return nil, nil
			}
			return nil, e
		}
		resp, e := icmp.ParseMessage(proto, buf[:n])
		if e != nil || resp.Type != reply {
			continue
		}
		b, ok := resp.Body.(*icmp.Echo)
		if a, yes := peer.(*net.UDPAddr); yes && ok && a.IP.Equal(ip.AsSlice()) && bytes.Equal(payload, b.Data) {
			return number(float64(time.Since(start)) / 1e6), nil
		}
	}
}

// The UDP socket only targets a locally configured public IP, with a fixed
// diagnostic destination port. Linux returns ICMP diagnostics via MSG_ERRQUEUE.
func trace(ctx context.Context, label string, ip netip.Addr) (t Trace) {
	return traceMethod(ctx, label, ip, false)
}
func traceMethod(ctx context.Context, label string, ip netip.Addr, ping bool) (t Trace) {
	t.Label = label
	t.At = time.Now().Unix()
	t.Family = "IPv4"
	t.Hops = []Hop{}
	ip = ip.Unmap()
	family, level, ttlOpt, errOpt := unix.AF_INET, unix.IPPROTO_IP, unix.IP_TTL, unix.IP_RECVERR
	var target unix.Sockaddr
	if ip.Is4() {
		target = &unix.SockaddrInet4{Addr: ip.As4(), Port: 33434}
	} else {
		t.Family = "IPv6"
		family, level, ttlOpt, errOpt = unix.AF_INET6, unix.IPPROTO_IPV6, unix.IPV6_UNICAST_HOPS, unix.IPV6_RECVERR
		target = &unix.SockaddrInet6{Addr: ip.As16(), Port: 33434}
	}
	proto := 0
	var kind, reply icmp.Type = ipv4.ICMPTypeEcho, ipv4.ICMPTypeEchoReply
	if ping {
		proto = unix.IPPROTO_ICMP
		if ip.Is6() {
			proto = unix.IPPROTO_ICMPV6
			kind, reply = ipv6.ICMPTypeEchoRequest, ipv6.ICMPTypeEchoReply
		}
	}
	fd, e := unix.Socket(family, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, proto)
	if e != nil {
		t.Error = "无法创建诊断套接字"
		return
	}
	defer unix.Close(fd)
	if unix.SetsockoptInt(fd, level, errOpt, 1) != nil || unix.Connect(fd, target) != nil {
		t.Error = "系统不支持或网络不可达"
		return
	}
	data, oob := make([]byte, 128), make([]byte, 512)
	// Retry at most four missing hops once on the same socket. The
	// payload distinguishes delayed responses from the second attempt.
	retries := 4
	var nonce [12]byte
	events := int16(unix.POLLERR)
	if ping {
		retries = 0
		rand.Read(nonce[:])
		events |= unix.POLLIN
	}
	for ttl := 1; ttl <= 32 && ctx.Err() == nil; ttl++ {
		h := Hop{TTL: ttl}
		if unix.SetsockoptInt(fd, level, ttlOpt, ttl) != nil {
			t.Error = "系统拒绝设置跳数"
			return
		}
		stop := false
		for attempt := byte(0); attempt < 2 && ctx.Err() == nil; attempt++ {
			if attempt > 0 {
				if retries == 0 || h.Address != "" || stop {
					break
				}
				retries--
			}
			start := time.Now()
			packet := []byte{byte(ttl), 86, 80, 83, attempt}
			if ping {
				msg := icmp.Message{Type: kind, Body: &icmp.Echo{Seq: ttl, Data: nonce[:]}}
				packet, e = msg.Marshal(nil)
				if e != nil {
					t.Error = "本机发送失败"
					return
				}
			}
			if _, e = unix.Write(fd, packet); e != nil {
				t.Error = "本机发送失败"
				return
			}
			for time.Since(start) < 800*time.Millisecond {
				timeout := int(time.Until(start.Add(800 * time.Millisecond)).Milliseconds())
				poll := []unix.PollFd{{Fd: int32(fd), Events: events}}
				n, e := unix.Poll(poll, max(1, timeout))
				if e == unix.EINTR {
					continue
				}
				if n <= 0 {
					break
				}
				if ping && poll[0].Revents&unix.POLLIN != 0 {
					size, err := unix.Read(fd, data)
					if err == nil {
						msg, err := icmp.ParseMessage(proto, data[:size])
						if err != nil || msg.Type != reply {
							continue
						}
						body, ok := msg.Body.(*icmp.Echo)
						if !ok || body.Seq != ttl || !bytes.Equal(body.Data, nonce[:]) {
							continue
						}
						h.Address = ip.String()
						h.MS = number(float64(time.Since(start)) / 1e6)
						t.Reached, stop = true, true
						break
					}
				}
				l, m, _, _, e := unix.Recvmsg(fd, data, oob, unix.MSG_ERRQUEUE|unix.MSG_DONTWAIT)
				if e != nil {
					break
				}
				if ping {
					if l < 8 || int(binary.BigEndian.Uint16(data[6:8])) != ttl {
						continue
					}
				} else if (l > 0 && int(data[0]) != ttl) || (l >= 5 && data[4] != attempt) {
					continue
				}
				controls, _ := unix.ParseSocketControlMessage(oob[:m])
				for _, c := range controls {
					b := c.Data
					if int(c.Header.Level) != level || int(c.Header.Type) != errOpt || len(b) < 24 {
						continue
					}
					var a netip.Addr
					if ip.Is4() && b[4] == unix.SO_EE_ORIGIN_ICMP {
						a, _ = netip.AddrFromSlice(b[20:24])
						stop = b[5] == 3
					} else if ip.Is6() && b[4] == unix.SO_EE_ORIGIN_ICMP6 && len(b) >= 40 {
						a, _ = netip.AddrFromSlice(b[24:40])
						stop = b[5] == 1
					}
					if !a.IsValid() || a.IsUnspecified() {
						continue
					}
					h.Address = a.String()
					h.MS = number(float64(time.Since(start)) / 1e6)
					if a == ip && !ping {
						t.Reached = true
						stop = true
					}
				}
				break
			}
		}
		t.Hops = append(t.Hops, h)
		if stop {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(55 * time.Millisecond):
		}
	}
	return
}

type routeWorker struct {
	request    chan struct{}
	out        chan Trace
	running    atomic.Bool
	diagnostic sync.RWMutex
}

func newWorker() *routeWorker {
	return &routeWorker{request: make(chan struct{}, 1), out: make(chan Trace, 12)}
}
func (t Trace) method() string {
	if t.Alternate == "icmp-reached" {
		return "ICMP"
	}
	return "UDP"
}

type RouteAttempt struct {
	Method  string
	Reached bool
	Visible int
	At      int64
	Status  string
}

func routeAttempt(method string, t Trace) RouteAttempt {
	out := RouteAttempt{Method: method, Reached: t.Reached, At: t.At, Status: "unconfirmed"}
	for _, h := range t.Hops {
		if _, e := netip.ParseAddr(h.Address); e == nil {
			out.Visible++
		}
	}
	if t.Reached {
		out.Status = "reached"
	} else if t.Error != "" {
		out.Status = "unavailable"
	}
	return out
}

func chooseRoute(udp, alt Trace) Trace {
	if udp.Reached {
		return udp
	}
	attempts := []RouteAttempt{routeAttempt("UDP", udp), routeAttempt("ICMP", alt)}
	udp.Attempts = attempts
	alt.Attempts = attempts
	switch {
	case alt.Reached:
		alt.At = udp.At
		alt.Alternate = "icmp-reached"
		return alt
	case alt.Error != "":
		udp.Alternate = "icmp-unavailable"
	default:
		udp.Alternate = "icmp-unconfirmed"
	}
	return udp
}

func diagnose(ctx context.Context, label string, dst netip.Addr) Trace {
	primary := trace(ctx, label, dst)
	if primary.Reached || ctx.Err() != nil {
		primary.Attempts = []RouteAttempt{routeAttempt("UDP", primary)}
		return primary
	}
	return chooseRoute(primary, traceMethod(ctx, label, dst, true))
}

func (w *routeWorker) trigger() bool {
	if !w.running.CompareAndSwap(false, true) {
		return false
	}
	w.request <- struct{}{}
	return true
}

// A fresh hub or a newly configured label needs a baseline. Old databases
// already carry the evidence, including partial and unavailable results.
func (s *server) firstRoutes() {
	for key := range s.cfg.Returns {
		var seen int
		err := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM traces WHERE node=? AND label=?)", s.cfg.Name, key).Scan(&seen)
		if err != nil {
			log.Print("route history unavailable")
			return
		}
		if seen == 0 {
			s.ctx.trigger()
			return
		}
	}
}

func nextRoute(now time.Time) time.Time {
	local := now.In(time.FixedZone("UTC+8", 8*3600))
	next := time.Date(local.Year(), local.Month(), local.Day(), 21, 0, 0, 0, local.Location())
	if !next.After(now) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

func (w *routeWorker) loop(ctx context.Context, c Config) {
	if len(c.Returns) == 0 {
		return
	}
	timer := time.NewTimer(time.Until(nextRoute(time.Now())))
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			timer.Reset(time.Until(nextRoute(time.Now())))
			w.trigger()
		case <-w.request:
			// Keep the scheduler responsive while probes are running.
			go w.batch(ctx, c)
		}
	}
}
func (w *routeWorker) batch(ctx context.Context, c Config) {
	defer w.running.Store(false)
	w.diagnostic.Lock()
	defer w.diagnostic.Unlock()
	if ctx.Err() != nil {
		return
	}
	var wg sync.WaitGroup
	limit := make(chan struct{}, 3)
	for k, dest := range c.Returns {
		if ctx.Err() != nil {
			break
		}
		limit <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-limit }()
			item := diagnose(ctx, k, netip.MustParseAddr(dest))
			if c.Endpoint != "" {
				item.prepareUpload()
			}
			select {
			case w.out <- item:
			case <-ctx.Done():
			}
		}()
	}
	wg.Wait()
}

func (t Trace) valid(now int64) bool {
	switch t.Alternate {
	case "":
	case "icmp-reached":
		if !t.Reached {
			return false
		}
	case "icmp-unavailable", "icmp-unconfirmed":
		if t.Reached {
			return false
		}
	default:
		return false
	}
	if len(t.Attempts) > 2 {
		return false
	}
	for i, a := range t.Attempts {
		if (i == 0 && a.Method != "UDP") || (i == 1 && a.Method != "ICMP") || a.Visible < 0 || a.Visible > 32 || a.At < t.At-5 || a.At > now+10 ||
			(a.Status != "reached" && a.Status != "unconfirmed" && a.Status != "unavailable") || a.Reached != (a.Status == "reached") {
			return false
		}
	}
	if !label.MatchString(t.Label) || t.At > now+10 || t.At < now-600 || len(t.Hops) > 32 || len(t.Error) > 128 || (t.Family != "IPv4" && t.Family != "IPv6") {
		return false
	}
	for i, h := range t.Hops {
		if h.TTL != i+1 || h.MS != nil && (*h.MS < 0 || *h.MS > 60000) {
			return false
		}
		if h.Address != "" {
			if a, e := netip.ParseAddr(h.Address); e != nil || a.Zone() != "" {
				return false
			}
		}
	}
	return true
}

// Attach only a recent successful probe to the exact same literal
// destination. Labels alone and DNS names do not establish identity.
// saveTrace runs inside accept under s.mu. No new network traffic.
func (s *server) correlateTCP(id string, t *Trace) {
	t.TCPAt, t.TCPMS = 0, nil
	if id != s.cfg.Name || t.Reached {
		return
	}
	dst, e := netip.ParseAddr(s.cfg.Returns[t.Label])
	if e != nil {
		return
	}
	n := s.nodes[id]
	if n.Checked == 0 || n.Checked < t.At-90 || n.Checked > t.At+90 {
		return
	}
	var matched *float64
	for key, target := range s.cfg.Targets {
		host, _, err := net.SplitHostPort(target)
		if err != nil {
			continue
		}
		ip, err := netip.ParseAddr(host)
		if err != nil || ip.Unmap() != dst.Unmap() {
			continue
		}
		if ms := n.Probes["tcp/"+key]; ms != nil {
			if matched != nil {
				return
			}
			matched = ms
		}
	}
	if matched != nil {
		t.TCPAt, t.TCPMS = n.Checked, matched
	}
}
func (s *server) saveTrace(id string, t Trace) error {
	s.correlateTCP(id, &t)
	t.Hops = append([]Hop(nil), t.Hops...)
	if id == s.cfg.Name {
		t.identify()
	} else {
		t.identifyReported()
		// Legacy agents omit the prefix length. Their reports never establish
		// exact hop addresses; convert before using local handoff data.
		t.mask()
	}
	t.RouteKey = ""
	if id == s.cfg.Name && s.cfg.Returns[t.Label] != "" && s.admin != "" {
		t.RouteKey = routeFingerprint(s.admin, s.cfg.Returns[t.Label])
	}
	t.Quality = qualityLabel(t.Hops)
	ev := routeEvidence(t, s.cfg.EntranceRecords)
	t.Details = &ev
	t.EvidenceSnapshot = routeEvidenceSnapshot
	t.Reinterpretation = nil
	t.LegacyEvidence = nil
	t.mask()
	body, e := json.Marshal(t)
	if e != nil {
		return e
	}
	sig := t.signature()
	_, e = s.db.Exec("INSERT OR IGNORE INTO traces VALUES(?,?,?,?,?)", id, t.Label, t.At, sig, body)
	if e != nil {
		return e
	}
	rows, e := s.db.Query("SELECT payload FROM traces WHERE node=? AND label=? ORDER BY stamp DESC LIMIT 6", id, t.Label)
	if e != nil {
		return e
	}
	var a []string
	method := t.method()
	for rows.Next() {
		var v []byte
		if e = rows.Scan(&v); e != nil {
			rows.Close()
			return e
		}
		// Re-evaluate prior evidence with the same rules across upgrades.
		var past Trace
		if err := json.Unmarshal(v, &past); err != nil {
			rows.Close()
			return err
		}
		if past.method() != method {
			break
		}
		past.summarize()
		a = append(a, past.signature())
	}
	rows.Close()
	if len(a) == 6 && a[0] != "" && a[3] != "" && a[0] == a[1] && a[1] == a[2] && a[3] == a[4] && a[4] == a[5] && a[0] != a[3] {
		_, e = s.db.Exec("INSERT OR IGNORE INTO events VALUES(?,?,?,?)", id, t.Label+" 回程变化 · "+a[3]+" → "+a[0], t.At, t.At)
	}
	return e
}
func (s *server) routeAPI(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("node")
	if !s.known(id) {
		w.WriteHeader(400)
		return
	}
	if r.Method == "POST" {
		s.guard.Lock()
		defer s.guard.Unlock()
		if id == s.cfg.Name && len(s.cfg.Returns) == 0 {
			w.WriteHeader(422)
			return
		}
		if id == s.cfg.Name {
			if !s.ctx.trigger() {
				w.WriteHeader(http.StatusConflict)
				return
			}
		} else {
			if s.pending[id] {
				w.WriteHeader(http.StatusConflict)
				return
			}
			s.pending[id] = true
		}
		w.WriteHeader(202)
		return
	}
	query := "SELECT payload FROM traces WHERE node=? ORDER BY stamp DESC LIMIT 60"
	args := []any{id}
	history := r.URL.Query().Get("history")
	if history != "" {
		if !label.MatchString(history) {
			w.WriteHeader(400)
			return
		}
		// One bounded snapshot per UTC+8 calendar day, including today.
		query = `SELECT payload FROM traces WHERE node=? AND label=? AND stamp IN
          (SELECT max(stamp) FROM traces WHERE node=? AND label=? AND stamp>=?
           GROUP BY (stamp+28800)/86400) ORDER BY stamp DESC LIMIT 30`
		args = []any{id, history, id, history, (time.Now().Unix()+28800)/86400*86400 - 28800 - 29*86400}
	}
	rows, e := s.db.Query(query, args...)
	if e != nil {
		log.Print(e)
		w.WriteHeader(500)
		return
	}
	defer rows.Close()
	out := []Trace{}
	for rows.Next() {
		var data []byte
		var t Trace
		if rows.Scan(&data) != nil || json.Unmarshal(data, &t) != nil {
			continue
		}
		t.RouteKey = ""
		if t.Quality == nil {
			t.Quality = qualityLabel(t.Hops)
		} else if t.Quality.EntryAS == 4134 || (t.Quality.EntryAS == 4809 && t.Quality.Transit == "NoData") {
			// Re-evaluate only the corrected near-origin pattern; preserve original records.
			if adjusted := qualityLabel(t.Hops); adjusted.Transit == "AS4134" && adjusted.EntryAS == 4809 {
				t.Quality = adjusted
			}
		}
		t.interpretStoredRoute(s.cfg.EntranceRecords, time.Now().Unix())
		if history != "" {
			t.Hops = nil
		}
		out = append(out, t)
	}
	repeats(out)
	jsonOut(w, out)
}

func (t *Trace) mask() {
	for i, h := range t.Hops {
		if ip, e := netip.ParseAddr(h.Address); e == nil {
			bits := 24
			if ip.Is6() {
				bits = 48
			}
			if !publicIP(ip) {
				t.Hops[i].Address = ""
				continue
			}
			t.Hops[i].Address = netip.PrefixFrom(ip, bits).Masked().String()
		}
	}
}

// Keep host addresses out of agent reports. Only report masked networks and ASNs.
func (t *Trace) prepareUpload() {
	t.identify()
	t.mask()
	for i, h := range t.Hops {
		t.Hops[i].Address, _, _ = strings.Cut(h.Address, "/")
	}
}
