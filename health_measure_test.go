package main

import (
	"context"
	"net"
	"net/netip"
	"syscall"
	"testing"
	"time"
)

func TestHealthTCPControlledLoopback(t *testing.T) {
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer ln.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	pin := ln.Addr().(*net.TCPAddr).AddrPort()
	m := HealthMeasurement{}
	d := net.Dialer{}
	for i := 0; i < 5; i++ {
		s := measureHealthTCP(ctx, pin, d.DialContext)
		if s.MS == nil || s.Failure != "" {
			t.Fatal(s)
		}
		m.Attempts = append(m.Attempts, s)
	}
	summarizeHealth(&m)
	if m.Status != "success" || m.Median == nil {
		t.Fatal(m)
	}
	bad := measureHealthTCP(ctx, pin, func(context.Context, string, string) (net.Conn, error) {
		return nil, syscall.ECONNREFUSED
	})
	if bad.MS != nil || bad.Failure != "refused" {
		t.Fatal(bad)
	}
}

func TestHealthNeverRanksInsufficientSamples(t *testing.T) {
	m := HealthMeasurement{Attempts: []HealthSample{{MS: number(4)}, {MS: number(2)}, {Failure: "timeout"}}}
	summarizeHealth(&m)
	if m.Median != nil || m.Status != "insufficient" {
		t.Fatal(m)
	}
	m.Attempts = append(m.Attempts, HealthSample{MS: number(3)}, HealthSample{MS: number(8)})
	summarizeHealth(&m)
	if m.Median == nil || *m.Median != 3.5 {
		t.Fatal(m)
	}
}

func TestHealthSelectCannotOverrideApprovedAddress(t *testing.T) {
	c := HealthCatalog{Version: "test", Targets: []HealthTarget{
		{ID: "one", Alias: "synthetic", Address: "59.43.1.1", Province: "JX", Carrier: "telecom", Protocol: "tcp", Family: "IPv4", Source: "fixture", Port: 443, VerifiedAt: "2026-01-01T00:00:00Z"},
	}}
	if _, e := c.selectTargets("custom", "IPv4", "tcp", []string{"127.0.0.1:8008"}); e == nil {
		t.Fatal("arbitrary address accepted")
	}
	got, e := c.selectTargets("national", "IPv4", "tcp", nil)
	if e != nil || len(got) != 1 || got[0].Address != "59.43.1.1" {
		t.Fatalf("%+v, %v", got, e)
	}
	a := netip.MustParseAddr(got[0].Address)
	if !publicIP(a) {
		t.Fatal("not pinned to approved public address")
	}
}
