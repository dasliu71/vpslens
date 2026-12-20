//go:build linux

package main

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestV65LargePacketRealLoopbackAndTruncatedEcho(t *testing.T) {
	for _, both := range []bool{true, false} {
		srv, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if e != nil {
			t.Fatal(e)
		}
		_ = srv.SetDeadline(time.Now().Add(2 * time.Second))
		observed := make(chan int, 1)
		go func() {
			defer srv.Close()
			data := make([]byte, 2048)
			n, p, e := srv.ReadFromUDP(data)
			observed <- n
			if e != nil {
				return
			}
			if !both {
				n--
			}
			_, _ = srv.WriteToUDP(data[:n], p)
		}()
		dest := srv.LocalAddr().(*net.UDPAddr).AddrPort()
		if _, e := v65WANPacket(context.Background(), v65Target{Kind: "udp-echo", Address: netip.MustParseAddr("127.0.0.1"), Port: dest.Port()}); !errors.Is(e, errV65PacketApproval) {
			t.Fatalf("public path admitted loopback: %v", e)
		}
		got, e := v65UDPEcho1400(context.Background(), dest)
		if n := <-observed; n != 1372 {
			t.Fatalf("actual server received %d UDP payload bytes", n)
		}
		if !got.Loopback || !got.DontFragment || got.IPv4Bytes != 1400 || got.PayloadBytes != 1372 ||
			got.ExactEcho != both || (e == nil) != both {
			t.Fatalf("unexpected verification: %+v, %v", got, e)
		}
		if !both && got.Status != "mismatched-echo" {
			t.Fatalf("truncated result: %+v", got)
		}
	}
}

func TestV65PMTU1400UsesCorrelatedLocalPortEvidence(t *testing.T) {
	srv, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	dest := srv.LocalAddr().(*net.UDPAddr).AddrPort()
	srv.Close()
	ev, e := v65UDPPMTU1400(context.Background(), dest)
	if e != nil || !ev.DontFragment || !ev.ExactPortUnreachable || ev.ExactEcho || !ev.Loopback || ev.IPv4Bytes != 1400 {
		t.Fatalf("single DF UDP probe did not preserve distinct endpoint evidence: %+v %v", ev, e)
	}
}
