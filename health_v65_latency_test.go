package main

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"testing"
	"time"
)

func v65SixRegionFixture() []v65Target {
	var out []v65Target
	for _, r := range []string{"JX", "BJ", "SH", "GD", "ZJ", "SC"} {
		for _, c := range healthCarriers {
			addr := netip.MustParseAddr(fmt.Sprintf("1.1.1.%d", len(out)+1))
			out = append(out, v65Target{ID: r + "-" + c, Kind: "latency", Province: r, Carrier: c, Address: addr, Port: 443, Protocols: []string{"tcp-connect"}, OperatorEvidence: "synthetic", PermissionEvidence: "synthetic", CheckedAt: time.Now()})
		}
	}
	return out
}

func TestV65LatencyMatrixAndCancellation(t *testing.T) {
	catalog := v65SixRegionFixture()
	count := 0
	dial := func(_ context.Context, n, a string) (net.Conn, error) {
		count++
		if n != "tcp4" {
			t.Errorf("unexpected connection family %s", n)
		}
		x, y := net.Pipe()
		y.Close()
		return x, nil
	}
	report, err := v65MeasureLatencyWithSpacing(context.Background(), "JX", catalog, dial, nil, 0)
	if err != nil || len(report) != 18 || count != 360 {
		t.Fatalf("expected 18 groups and 360 calls: %d, %d, %v", len(report), count, err)
	}
	for i, row := range report {
		if row.Stats.Valid != 20 || !row.Stats.Comparable || len(row.Attempts) != 20 || (i < 3 && row.Province != "JX") {
			t.Fatalf("incorrect result: %+v", row)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	count = 0
	rows, err := v65MeasureLatencyWithSpacing(ctx, "JX", catalog, dial, func(v65LatencyResult) { cancel() }, 0)
	if err != context.Canceled || len(rows) != 1 || count != 20 {
		t.Fatalf("made calls after cancelled: %d, %d, %v", len(rows), count, err)
	}
	catalog[0].PermissionEvidence = ""
	count = 0
	_, err = v65MeasureLatencyWithSpacing(context.Background(), "JX", catalog, dial, nil, 0)
	if err == nil || count != 0 {
		t.Fatalf("called without verified inventory: %d, %v", count, err)
	}
}
