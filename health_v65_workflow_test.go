package main

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

type v65WorkflowSpeed struct{ calls, bytes *atomic.Uint64 }

func (m v65WorkflowSpeed) wireReservation(v65Target, v65TransferLimits) (uint64, error) {
	return 200_000, nil
}
func (m v65WorkflowSpeed) Measure(_ context.Context, _ v65Target, d v65Direction, _ v65TransferLimits) (v65TransferSample, error) {
	m.calls.Add(1)
	m.bytes.Add(8192)
	return v65TransferSample{Direction: d, ReceivedBytes: 4096, Duration: time.Second, Connections: 1}, nil
}

func v65WorkflowInventory() []v65Target {
	latency := v65SixRegionFixture()
	out := append([]v65Target(nil), latency...)
	for i, entry := range latency {
		if entry.Province == "ZJ" || entry.Province == "SC" {
			continue
		}
		entry.ID += "-route"
		entry.Kind = "route"
		entry.Address = netip.MustParseAddr(fmt.Sprintf("1.1.2.%d", i+1))
		entry.Protocols = []string{"tcp", "udp"}
		out = append(out, entry)
	}
	for i := 0; i < 14; i++ {
		entry := v65Target{ID: fmt.Sprintf("site-%02d", i), Kind: "international", Address: netip.MustParseAddr(fmt.Sprintf("1.1.3.%d", i+1)), Port: 5201,
			Protocols: []string{"upload", "download"}, OperatorEvidence: "fixture", PermissionEvidence: "fixture", CheckedAt: time.Now()}
		if i < 6 {
			entry.Kind = "domestic"
			entry.Carrier = healthCarriers[i%3]
		}
		out = append(out, entry)
	}
	return out
}

func TestV65WorkflowConnectsStagesAndSavesAllFixtureReportEntries(t *testing.T) {
	db, e := sql.Open("sqlite3", filepath.Join(t.TempDir(), "workflow.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := v65JobStore{db}
	if e = s.initialize(); e != nil {
		t.Fatal(e)
	}
	var bytes, speeds atomic.Uint64
	latencies, routes := 0, 0
	w := v65Workflow{
		plan:     v65Plan{Targets: v65WorkflowInventory(), QuotaRemaining: v65TrialMax + 1, Budget: v65TrialMax, CounterVerified: true},
		priority: "JX", reserve: 128 << 20, warning: func(uint64) {},
		meter: func() (v65Meter, error) { return v65Meter{RX: bytes.Load(), TX: 7}, nil },
		basic: func(context.Context) (NetworkSettings, error) { return NetworkSettings{MTU: 1500}, nil },
		dial: func(context.Context, string, string) (net.Conn, error) {
			latencies++
			a, b := net.Pipe()
			b.Close()
			return a, nil
		},
		routes: v65FakeRoute(func(_ context.Context, a netip.AddrPort, _ string) (v65RouteProbe, error) {
			routes++
			return v65RouteProbe{Attempted: true, DestinationConfirmed: true, Hops: []Hop{{TTL: 1, Address: a.Addr().String(), MS: number(3)}}}, nil
		}),
		speed: v65WorkflowSpeed{calls: &speeds, bytes: &bytes}, limits: v65TransferLimits{MaxPayload: 8000, MinPayload: 1000, MinDuration: time.Millisecond, Timeout: 2 * time.Second},
	}
	stages, e := w.prepare()
	if e != nil {
		t.Fatal(e)
	}
	id := "v65-workflow-fixture-01"
	if ok, e := s.start(id, time.Now()); !ok || e != nil {
		t.Fatalf("start: %v %v", ok, e)
	}
	worker := v65JobWorker{store: s}
	worker.run(context.Background(), id, stages)
	run, e := s.read(id)
	if e != nil || run.State != "complete" || run.Bytes != 28*8192 || latencies != 360 || routes != 24 || speeds.Load() != 28 {
		t.Fatalf("stage orchestration: %+v %v; %d/%d/%d", run, e, latencies, routes, speeds.Load())
	}
	evidence, e := s.evidence(id)
	if e != nil || len(evidence) != 57 || evidence[0].Local == nil || evidence[0].Local.MTU != 1500 {
		t.Fatalf("evidence not persisted: %d %v", len(evidence), e)
	}
	optional := w
	optional.plan.DomesticOptional = true
	optional.plan.Targets = nil
	for _, target := range w.plan.Targets {
		if target.Kind != "domestic" {
			optional.plan.Targets = append(optional.plan.Targets, target)
		}
	}
	extra, e := optional.prepare()
	if e != nil {
		t.Fatal(e)
	}
	const optionalID = "v65-optional-fixture-02"
	if ok, er := s.start(optionalID, time.Now()); !ok || er != nil {
		t.Fatalf("optional start: %v %v", ok, er)
	}
	worker.run(context.Background(), optionalID, extra)
	partial, e := s.read(optionalID)
	if e != nil || partial.State != "partial" || partial.Stage != 5 || partial.Done != 8 || speeds.Load() != 44 {
		t.Fatalf("optional measurement was mislabeled or skipped international stations: %+v %v", partial, e)
	}
	reopened, e := s.evidence(optionalID)
	if e != nil || !slices.ContainsFunc(reopened, func(row v65Evidence) bool {
		return row.Stage == 4 && row.Speed != nil && row.Speed.Status == "domestic-unavailable" &&
			row.Speed.Download == nil && row.Speed.Upload == nil && !row.Speed.WireReliable
	}) {
		t.Fatal("the explicit no-data record did not survive readback")
	}
	bad := w
	bad.plan.Targets = slicesCopyV65(w.plan.Targets)
	bad.plan.Targets[0].PermissionEvidence = ""
	if _, e = bad.prepare(); e == nil {
		t.Fatal("unverified target allowed to start")
	}
}

func slicesCopyV65(in []v65Target) []v65Target { return append([]v65Target(nil), in...) }
