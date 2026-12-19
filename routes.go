package main

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strings"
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

var carriers = map[uint32]string{4134: "电信 163", 4809: "电信 CN2", 23764: "电信 CTGNet", 4837: "联通 4837", 9929: "联通 9929", 9808: "移动 CMNET", 58453: "移动 CMI", 58807: "移动 CMIN2", 10099: "联通国际", 6939: "HE", 174: "Cogent", 2914: "NTT", 3491: "PCCW", 3257: "GTT", 1299: "Arelion", 3356: "Lumen"}

type Hop struct {
	TTL     int
	Address string
	AS      uint32
	Carrier string
	MS      *float64
}
type Trace struct {
	Label, Family    string
	At               int64
	Reached          bool
	Hops             []Hop
	Error            string
	Path, Confidence string
}

func (t *Trace) identify()         { t.classify(false) }
func (t *Trace) identifyReported() { t.classify(true) }
func (t *Trace) classify(agent bool) {
	seen := map[string]bool{}
	var names []string
	matched := 0
	for i := range t.Hops {
		h := &t.Hops[i]
		h.Carrier = ""
		if !agent {
			h.AS = 0
		}
		if ip, e := netip.ParseAddr(h.Address); e == nil && publicIP(ip) {
			if !agent {
				h.AS = lookup(ip)
			}
			h.Carrier = carriers[h.AS]
			if h.Carrier != "" {
				matched++
				if !seen[h.Carrier] {
					names = append(names, h.Carrier)
					seen[h.Carrier] = true
				}
			}
		}
	}
	t.Path = strings.Join(names, " → ")
	t.Confidence = "不足"
	if len(names) == 0 {
		t.Path = "未知"
	} else if t.Reached && matched >= 2 {
		t.Confidence = "较高"
	} else {
		t.Confidence = "有限"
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
	fd, e := unix.Socket(family, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, 0)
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
	for ttl := 1; ttl <= 32 && ctx.Err() == nil; ttl++ {
		h := Hop{TTL: ttl}
		if unix.SetsockoptInt(fd, level, ttlOpt, ttl) != nil {
			t.Error = "系统拒绝设置跳数"
			return
		}
		start := time.Now()
		if _, e = unix.Write(fd, []byte{byte(ttl), 86, 80, 83}); e != nil {
			t.Error = "本机发送失败"
			return
		}
		stop := false
		for time.Since(start) < 800*time.Millisecond {
			timeout := int(time.Until(start.Add(800 * time.Millisecond)).Milliseconds())
			poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLERR}}
			n, e := unix.Poll(poll, max(1, timeout))
			if e == unix.EINTR {
				continue
			}
			if n <= 0 {
				break
			}
			l, m, _, _, e := unix.Recvmsg(fd, data, oob, unix.MSG_ERRQUEUE|unix.MSG_DONTWAIT)
			if e != nil {
				break
			}
			if l > 0 && int(data[0]) != ttl {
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
				if a == ip {
					t.Reached = true
					stop = true
				}
			}
			break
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
	request chan struct{}
	out     chan Trace
	running atomic.Bool
}

func newWorker() *routeWorker {
	return &routeWorker{request: make(chan struct{}, 1), out: make(chan Trace, 12)}
}
func (w *routeWorker) trigger() {
	if !w.running.Load() {
		select {
		case w.request <- struct{}{}:
		default:
		}
	}
}
func (w *routeWorker) loop(ctx context.Context, c Config) {
	if len(c.Returns) == 0 {
		return
	}
	w.trigger()
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	last := ""
	for {
		select {
		case <-ctx.Done():
			return
		case stamp := <-tick.C:
			t := stamp.UTC().Add(8 * time.Hour)
			key := t.Format("2006010215")
			if (t.Hour()%6 == 0 || t.Hour() == 21) && t.Minute() == 0 && key != last {
				last = key
				w.trigger()
			}
		case <-w.request:
			w.running.Store(true)
			for k, dest := range c.Returns {
				if ctx.Err() != nil {
					return
				}
				item := trace(ctx, k, netip.MustParseAddr(dest))
				if c.Endpoint != "" {
					item.prepareUpload()
				}
				select {
				case w.out <- item:
				case <-ctx.Done():
					return
				}
			}
			w.running.Store(false)
		}
	}
}
func (t Trace) valid(now int64) bool {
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
func (s *server) saveTrace(id string, t Trace) error {
	t.Hops = append([]Hop(nil), t.Hops...)
	if id == s.cfg.Name {
		t.identify()
	} else {
		t.identifyReported()
	}
	t.mask()
	body, e := json.Marshal(t)
	if e != nil {
		return e
	}
	sig := ""
	if t.Path != "未知" && t.Reached {
		sig = t.Family + " " + t.Path
	}
	_, e = s.db.Exec("INSERT OR IGNORE INTO traces VALUES(?,?,?,?,?)", id, t.Label, t.At, sig, body)
	if e != nil {
		return e
	}
	rows, e := s.db.Query("SELECT signature FROM traces WHERE node=? AND label=? ORDER BY stamp DESC LIMIT 6", id, t.Label)
	if e != nil {
		return e
	}
	var a []string
	for rows.Next() {
		var v string
		if e = rows.Scan(&v); e != nil {
			rows.Close()
			return e
		}
		a = append(a, v)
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
		now := time.Now().Unix()
		if now-s.lastJobs[id] < 300 {
			w.WriteHeader(429)
			return
		}
		s.lastJobs[id] = now
		if id == s.cfg.Name {
			s.ctx.trigger()
		} else {
			s.pending[id] = true
		}
		w.WriteHeader(202)
		return
	}
	rows, e := s.db.Query("SELECT payload FROM traces WHERE node=? ORDER BY stamp DESC LIMIT 60", id)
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
		t.mask()
		out = append(out, t)
	}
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
