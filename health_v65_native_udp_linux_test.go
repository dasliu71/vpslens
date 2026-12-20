//go:build linux

package main

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
)

func TestV65NativeUDPHasRealLoopbackEndpointAndDoesNotClaimTCP(t *testing.T) {
	srv, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	dst := srv.LocalAddr().(*net.UDPAddr).AddrPort()
	srv.Close()
	a := v65NativeUDP{approved: map[netip.AddrPort]bool{dst: true}}
	if _, e = a.Trace(context.Background(), dst, "tcp"); !errors.Is(e, errV65UDPOnly) {
		t.Fatalf("UDP path offered as TCP: %v", e)
	}
	if _, e = a.Trace(context.Background(), dst, "udp"); !errors.Is(e, errV65Approval) {
		t.Fatalf("public adapter admitted loopback: %v", e)
	}
	proof, e := v65UDPErrorQueue(context.Background(), dst, 1)
	if e != nil || !proof.Attempted || !proof.DestinationConfirmed || len(proof.Hops) != 1 || proof.Hops[0].Address != "127.0.0.1" {
		t.Fatalf("real loopback error queue did not confirm the exact port-unreachable source: %+v %v", proof, e)
	}
}
