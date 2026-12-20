//go:build linux

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestV65IPerfPerSiteAdmission(t *testing.T) {
	target, lim := v65SampleFixture()
	site := v65IPerfSite{ID: target.ID, Address: netip.AddrPortFrom(target.Address, target.Port), PacingBPS: 4 << 20, SampleRequest: 1 << 20, WarmupRequest: 128 << 10, MaxWireBytes: 8 << 20, StopReserve: 1 << 20, PermissionEvidence: target.PermissionEvidence}
	lim.MaxPayload = 2 << 20
	if !site.valid(lim) {
		t.Fatal("valid bounded policy rejected")
	}
	tooSmall := site
	tooSmall.StopReserve = 17
	if tooSmall.valid(lim) {
		t.Fatal("insufficient stop margin accepted")
	}
	bad := site
	bad.WarmupRequest = lim.MaxPayload
	if bad.valid(lim) {
		t.Fatal("warm-up not reserved")
	}
	adapter := &v65IPerfAdapter{Sites: map[string]v65IPerfSite{site.ID: site}}
	_, e := adapter.Measure(context.Background(), target, v65Upload, lim)
	if !errors.Is(e, errV65IPerfPolicy) {
		t.Fatal("upload permission alone does not admit iPerf3")
	}
	target.Protocols = append(target.Protocols, "iperf3")
	target.Port++
	_, e = adapter.Measure(context.Background(), target, v65Download, lim)
	if !errors.Is(e, errV65IPerfPolicy) {
		t.Fatal("accepted endpoint change")
	}
}

func TestV65PartialErrorStillCountsWire(t *testing.T) {
	target, lim := v65SampleFixture()
	var total atomic.Uint64
	total.Store(200)
	read := func() (v65Meter, error) { return v65Meter{RX: total.Load(), TX: total.Load()}, nil }
	gate := newV65TrafficGate(v65Meter{RX: total.Load(), TX: total.Load()}, 2_000_000, 100_000)
	adapter := v65FakeAdapter(func(_ context.Context, _ v65Target, _ v65Direction, _ v65TransferLimits) (v65TransferSample, error) {
		total.Add(9000)
		return v65TransferSample{}, errors.New("partial")
	})
	res := v65MeasureThroughput(context.Background(), target, lim, &gate, read, nil, adapter)
	if res.Status != "measurement-failed" || !res.WireReliable || res.ObservedWireBytes != 18000 {
		t.Fatalf("lost partial wire usage: %+v", res)
	}
}

// Controlled fixture only. Both directions execute the official tool and actual
// kernel TCP connections on loopback, not an emulated JSON producer or WAN.
func TestV65IPerfControlledLoopback(t *testing.T) {
	path := os.Getenv("V65_IPERF3_TEST_BINARY")
	if path == "" {
		t.Skip("provide a verified private iperf3 binary for real loopback validation")
	}
	hash, ver := os.Getenv("V65_IPERF3_TEST_SHA256"), os.Getenv("V65_IPERF3_TEST_VERSION")
	if _, e := newV65IPerfTool(context.Background(), path, strings.Repeat("0", 64), ver); e == nil {
		t.Fatal("digest mismatch accepted")
	}
	tool, e := newV65IPerfTool(context.Background(), path, hash, ver)
	if e != nil {
		t.Fatal(e)
	}
	listener, e := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IP{127, 0, 0, 1}, Port: 0})
	if e != nil {
		t.Fatal(e)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	srv := exec.Command(path, "-s", "-B", "127.0.0.1", "-p", strconv.Itoa(port), "--forceflush")
	srv.Env = []string{"LC_ALL=C"}
	stdout, e := srv.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = srv.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { srv.Process.Kill(); srv.Wait() }()
	ready := make(chan struct{})
	go func() {
		scan := bufio.NewScanner(stdout)
		connected := false
		for scan.Scan() {
			if !connected && strings.Contains(scan.Text(), "Server listening on") {
				close(ready)
				connected = true
			}
		}
	}()
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Fatal("loopback-only fixture did not start")
	}
	read := func() (v65Meter, error) {
		raw, err := os.ReadFile("/proc/net/dev")
		if err != nil {
			return v65Meter{}, err
		}
		for _, line := range strings.Split(string(raw), "\n") {
			x := strings.Fields(line)
			if len(x) != 17 || x[0] != "lo:" {
				continue
			}
			rx, e1 := strconv.ParseUint(x[1], 10, 64)
			tx, e2 := strconv.ParseUint(x[9], 10, 64)
			if e1 == nil && e2 == nil {
				return v65Meter{RX: rx, TX: tx}, nil
			}
		}
		return v65Meter{}, errors.New("no loopback interface counters")
	}
	physical := v65Target{ID: "fixture", Kind: "international", Address: netip.MustParseAddr("127.0.0.1"), Port: uint16(port)}
	site := v65IPerfSite{ID: physical.ID, Address: netip.AddrPortFrom(physical.Address, physical.Port), PacingBPS: 4 << 20,
		SampleRequest: 1 << 20, WarmupRequest: 128 << 10, MaxWireBytes: 8 << 20, StopReserve: 1 << 20, PermissionEvidence: "fixture"}
	lim := v65TransferLimits{MinPayload: 800000, MaxPayload: 2 << 20, MinDuration: time.Second, Timeout: 8 * time.Second}
	a := &v65IPerfAdapter{Tool: tool, Meter: read}
	logical, _ := v65SampleFixture()
	wrapped := v65FakeAdapter(func(ctx context.Context, _ v65Target, d v65Direction, l v65TransferLimits) (v65TransferSample, error) {
		return a.measurePinned(ctx, physical, site, d, l)
	})
	start, e := read()
	if e != nil {
		t.Fatal(e)
	}
	gate := newV65TrafficGate(start, 20<<20, 1<<20)
	res := v65MeasureThroughput(context.Background(), logical, lim, &gate, read, nil, wrapped)
	if res.Status != "complete" || !res.WireReliable || res.ObservedWireBytes < 4<<20 || res.Upload == nil || res.Download == nil {
		t.Fatalf("real bidirectional check incomplete: %+v", res)
	}
	for _, item := range []*v65TransferSample{res.Upload, res.Download} {
		p := item.IPerf
		if p == nil || p.SampleRequested != site.SampleRequest || p.WarmupReceived == 0 || p.WarmupSent == 0 ||
			p.WarmupDuration <= 0 || item.Duration < lim.MinDuration || max(p.SampleSent, item.ReceivedBytes)+max(p.WarmupReceived, p.WarmupSent) > lim.MaxPayload {
			t.Fatalf("incorrect sample: %+v", item)
		}
	}
	b, _ := json.Marshal(res)
	if strings.Contains(string(b), "127.0.0.1") || strings.Contains(string(b), "remote_host") || strings.Contains(string(b), "cookie") {
		t.Fatal("raw data leaked")
	}
	t.Logf("loopback combined device delta %d bytes; upload %d in %s, download %d in %s; warmup upload %d/download %d; pacing %d bits/s", res.ObservedWireBytes, res.Upload.ReceivedBytes, res.Upload.Duration, res.Download.ReceivedBytes, res.Download.Duration, res.Upload.IPerf.WarmupReceived, res.Download.IPerf.WarmupReceived, site.PacingBPS)
	// Cancel during a longer sample, retaining any transferred bytes, then
	// successfully perform a fresh measurement on the very same server.
	ctx, cancel := context.WithCancel(context.Background())
	stopTimer := time.AfterFunc(450*time.Millisecond, cancel)
	defer stopTimer.Stop()
	defer cancel()
	start, _ = read()
	gate = newV65TrafficGate(start, 20<<20, 1<<20)
	incomplete := v65MeasureThroughput(ctx, logical, lim, &gate, read, nil, wrapped)
	if !incomplete.WireReliable || incomplete.ObservedWireBytes == 0 || incomplete.Status != "cancelled" || incomplete.Download != nil {
		t.Fatalf("cancellation misreported: %+v", incomplete)
	}
	if _, e = a.measurePinned(context.Background(), physical, site, v65Upload, lim); e != nil {
		t.Fatalf("server not reusable after cancellation: %v", e)
	}
	t.Logf("cancelled loopback run: %s, observed %d bytes", incomplete.Status, incomplete.ObservedWireBytes)
}

type v65FixtureWireAdapter struct {
	v65FakeAdapter
}

func (v65FixtureWireAdapter) wireReservation(v65Target, v65TransferLimits) (uint64, error) {
	return 1800000, nil
}
func TestV65WireReservationIncludesOverhead(t *testing.T) {
	target, lim := v65SampleFixture()
	gate := newV65TrafficGate(v65Meter{}, 2_000_000, 300000)
	did := false
	a := v65FixtureWireAdapter{func(context.Context, v65Target, v65Direction, v65TransferLimits) (v65TransferSample, error) {
		did = true
		return v65TransferSample{}, nil
	}}
	read := func() (v65Meter, error) { return v65Meter{}, nil }
	res := v65MeasureThroughput(context.Background(), target, lim, &gate, read, nil, a)
	if did || res.Status != "traffic-budget" {
		t.Fatalf("payload-only reservation allowed test: %+v", res)
	}
}
