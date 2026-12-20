package main

import (
	"context"
	"errors"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"
)

type v65FakeAdapter func(context.Context, v65Target, v65Direction, v65TransferLimits) (v65TransferSample, error)

func (a v65FakeAdapter) Measure(c context.Context, t v65Target, d v65Direction, l v65TransferLimits) (v65TransferSample, error) {
	return a(c, t, d, l)
}

func v65SampleFixture() (v65Target, v65TransferLimits) {
	return v65Target{ID: "fixture", Kind: "international", Port: 5201, Address: netip.MustParseAddr("1.1.1.1"),
			OperatorEvidence: "synthetic only", PermissionEvidence: "synthetic only", CheckedAt: time.Now(), Protocols: []string{"upload", "download"}},
		v65TransferLimits{MinPayload: 100000, MaxPayload: 500000, MinDuration: time.Second, Timeout: 5 * time.Second}
}

func TestV65ThroughputPartialAndNoUnapprovedCalls(t *testing.T) {
	target, lim := v65SampleFixture()
	gate := newV65TrafficGate(v65Meter{}, 2_000_000, 100_000)
	meter := func() (v65Meter, error) { return v65Meter{}, nil }
	calls := 0
	fake := v65FakeAdapter(func(_ context.Context, _ v65Target, d v65Direction, _ v65TransferLimits) (v65TransferSample, error) {
		calls++
		if d == v65Download {
			return v65TransferSample{}, errors.New("sensitive detail")
		}
		return v65TransferSample{Direction: d, ReceivedBytes: 250000, Duration: time.Second, Connections: 1}, nil
	})
	rejected := target
	rejected.PermissionEvidence = ""
	out := v65MeasureThroughput(context.Background(), rejected, lim, &gate, meter, nil, fake)
	if calls != 0 || out.Status != "not-approved" {
		t.Fatalf("unapproved adapter invoked: %+v", out)
	}
	out = v65MeasureThroughput(context.Background(), target, lim, &gate, meter, nil, fake)
	if calls != 2 || out.Status != "measurement-failed" || out.Upload == nil || out.Download != nil || out.Upload.Mbps() != 2 {
		t.Fatalf("bad partial result: %+v, calls=%d", out, calls)
	}
}

func TestV65ThroughputWireGateCancelsActiveAdapter(t *testing.T) {
	target, lim := v65SampleFixture()
	gate := newV65TrafficGate(v65Meter{}, 10_000_000_000, 300_000_000)
	var bytes atomic.Uint64
	var warning atomic.Int64
	meter := func() (v65Meter, error) { return v65Meter{RX: bytes.Load()}, nil }
	fake := v65FakeAdapter(func(ctx context.Context, _ v65Target, d v65Direction, _ v65TransferLimits) (v65TransferSample, error) {
		if d != v65Upload {
			t.Error("must not start download after stopping")
		}
		bytes.Store(9_750_000_000)
		<-ctx.Done()
		return v65TransferSample{}, ctx.Err()
	})
	out := v65MeasureThroughput(context.Background(), target, lim, &gate, meter, func(uint64) { warning.Add(1) }, fake)
	if out.Status != "traffic-budget" || warning.Load() == 0 || out.Upload != nil {
		t.Fatalf("wire limit did not stop: %+v", out)
	}
}

func TestV65ThroughputRejectsShortSamples(t *testing.T) {
	target, lim := v65SampleFixture()
	gate := newV65TrafficGate(v65Meter{}, 2_000_000, 100_000)
	meter := func() (v65Meter, error) { return v65Meter{}, nil }
	fake := v65FakeAdapter(func(_ context.Context, _ v65Target, d v65Direction, _ v65TransferLimits) (v65TransferSample, error) {
		return v65TransferSample{Direction: d, ReceivedBytes: 250000, Duration: time.Millisecond, Connections: 1}, nil
	})
	out := v65MeasureThroughput(context.Background(), target, lim, &gate, meter, nil, fake)
	if out.Status != "invalid-sample" || out.Upload != nil {
		t.Fatalf("short request counted: %+v", out)
	}
}
