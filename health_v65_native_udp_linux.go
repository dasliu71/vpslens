//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net/netip"
	"time"

	"golang.org/x/sys/unix"
)

var errV65UDPOnly = errors.New("native error-queue traceroute is IPv4 UDP only; it does not provide TCP hops")

type v65NativeUDP struct{ approved map[netip.AddrPort]bool }

func (a v65NativeUDP) Trace(ctx context.Context, dest netip.AddrPort, transport string) (v65RouteProbe, error) {
	if transport != "udp" {
		return v65RouteProbe{}, errV65UDPOnly
	}
	if !a.approved[dest] || !dest.Addr().Is4() || !publicIP(dest.Addr()) || dest.Port() == 0 {
		return v65RouteProbe{}, errV65Approval
	}
	return v65UDPErrorQueue(ctx, dest, 24)
}

// Normal UDP sockets can receive their own ICMP errors via the Linux error
// queue without opening raw sockets. Do not run this for TCP. Each hop must
// quote the current nonce; replies without reliable correlation stay unknown.
func v65UDPErrorQueue(ctx context.Context, dest netip.AddrPort, hops int) (v65RouteProbe, error) {
	if hops < 1 || hops > 24 {
		return v65RouteProbe{}, errV65Approval
	}
	return v65UDPErrorQueueProbe(ctx, dest, 1, hops, 16, false)
}

func v65UDPErrorQueueProbe(ctx context.Context, dest netip.AddrPort, first, last, size int, df bool) (v65RouteProbe, error) {
	if ctx == nil || !dest.Addr().Is4() || dest.Port() == 0 || first < 1 || last < first || last > 64 ||
		size < 16 || size > v65LargeUDPBody || df && (first != 64 || last != 64 || size != v65LargeUDPBody) {
		return v65RouteProbe{}, errV65Approval
	}
	var out v65RouteProbe
	fd, e := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, unix.IPPROTO_UDP)
	if e != nil {
		return out, e
	}
	defer unix.Close(fd)
	if e = unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_RECVERR, 1); e != nil {
		return out, e
	}
	if df {
		if e = unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_MTU_DISCOVER, unix.IP_PMTUDISC_DO); e != nil {
			return out, e
		}
		n, e := unix.GetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_MTU_DISCOVER)
		if e != nil || n != unix.IP_PMTUDISC_DO {
			return out, errors.New("cannot verify IPv4 DF policy")
		}
	}
	if e = unix.Connect(fd, &unix.SockaddrInet4{Port: int(dest.Port()), Addr: dest.Addr().As4()}); e != nil {
		return out, e
	}
	data, oob := make([]byte, size+8), make([]byte, 512)
	for ttl := first; ttl <= last; ttl++ {
		if e = ctx.Err(); e != nil {
			return out, e
		}
		if e = unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_TTL, ttl); e != nil {
			return out, e
		}
		nonce := make([]byte, size)
		if _, e = rand.Read(nonce); e != nil {
			return out, e
		}
		start := time.Now()
		// A previously delayed socket error may surface on a send. Do not
		// reuse it as current-hop evidence or retry beyond the one probe.
		if n, e := unix.Write(fd, nonce); e != nil || n != len(nonce) {
			if e != nil {
				return out, e
			}
			return out, errors.New("UDP probe did not send a full payload")
		}
		out.Attempted = true
		h := Hop{TTL: ttl}
		limit := 700 * time.Millisecond
		if df {
			limit = 2500 * time.Millisecond
		}
		for time.Since(start) < limit {
			if e = ctx.Err(); e != nil {
				return out, e
			}
			p := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLERR}}
			if _, e = unix.Poll(p, 50); e != nil {
				if errors.Is(e, unix.EINTR) {
					continue
				}
				return out, e
			}
			if p[0].Revents&unix.POLLERR == 0 {
				continue
			}
			n, control, flags, _, e := unix.Recvmsg(fd, data, oob, unix.MSG_ERRQUEUE|unix.MSG_DONTWAIT)
			if e != nil || flags&(unix.MSG_TRUNC|unix.MSG_CTRUNC) != 0 || n < 16 || n > len(nonce) || !bytes.Equal(data[:n], nonce[:n]) {
				continue
			}
			addr, terminal := v65UDPICMPReply(oob[:control], dest.Addr())
			if !addr.IsValid() {
				continue
			}
			h.Address = addr.String()
			h.MS = number(float64(time.Since(start)) / float64(time.Millisecond))
			out.DestinationConfirmed = terminal
			break
		}
		out.Hops = append(out.Hops, h)
		if out.DestinationConfirmed {
			break
		}
	}
	return out, nil
}

func v65UDPICMPReply(oob []byte, dest netip.Addr) (netip.Addr, bool) {
	messages, e := unix.ParseSocketControlMessage(oob)
	if e != nil {
		return netip.Addr{}, false
	}
	for _, msg := range messages {
		d := msg.Data
		// sock_extended_err (16 bytes) plus sockaddr_in. Match IPv4
		// ICMP origin and the well-defined TTL exceeded / port unreachable
		// indications; other errors cannot confirm a destination.
		if msg.Header.Level != unix.IPPROTO_IP || msg.Header.Type != unix.IP_RECVERR || len(d) < 32 ||
			d[4] != unix.SO_EE_ORIGIN_ICMP || binary.NativeEndian.Uint16(d[16:18]) != unix.AF_INET {
			continue
		}
		addr, ok := netip.AddrFromSlice(d[20:24])
		if !ok || addr.IsUnspecified() {
			continue
		}
		if d[5] == 11 && d[6] == 0 {
			return addr, false
		}
		if d[5] == 3 && d[6] == 3 {
			return addr, addr == dest
		}
	}
	return netip.Addr{}, false
}
