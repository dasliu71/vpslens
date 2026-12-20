package main

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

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
	var bytes atomic.Uint64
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
	if e != nil || run.State != "complete" || run.Bytes != 0 || latencies != 360 || routes != 24 {
		t.Fatalf("stage orchestration: %+v %v; %d/%d", run, e, latencies, routes)
	}
	evidence, e := s.evidence(id)
	if e != nil || len(evidence) != 43 || evidence[0].Local == nil || evidence[0].Local.MTU != 1500 {
		t.Fatalf("evidence not persisted: %d %v", len(evidence), e)
	}
	bad := w
	bad.plan.Targets = slicesCopyV65(w.plan.Targets)
	bad.plan.Targets[0].PermissionEvidence = ""
	if _, e = bad.prepare(); e == nil {
		t.Fatal("unverified target allowed to start")
	}
}

func slicesCopyV65(in []v65Target) []v65Target { return append([]v65Target(nil), in...) }

func TestV65WorkflowPersistsGuardStopSeparatelyFromProgress(t *testing.T) {
	for _, reason := range []string{"interface-budget", "counter-invalid", "counter-unavailable"} {
		t.Run(reason, func(t *testing.T) {
			db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "guard.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			store := v65JobStore{db}
			if err := store.initialize(); err != nil {
				t.Fatal(err)
			}
			if ok, err := store.start("v65-guard-test-01", time.Now()); !ok || err != nil {
				t.Fatal(ok, err)
			}
			var wire atomic.Uint64
			var calls atomic.Int64
			var warnings atomic.Int64
			w := v65Workflow{
				plan:     v65Plan{Targets: v65WorkflowInventory(), Budget: v65DiagnosticLimit, QuotaRemaining: v65DiagnosticLimit, CounterVerified: true},
				priority: "JX", reserve: v65MinGlobalReserve,
				warning: func(uint64) { warnings.Add(1) },
				meter: func() (v65Meter, error) {
					n := wire.Load()
					if n == 1 && reason == "counter-unavailable" {
						return v65Meter{}, fmt.Errorf("private path")
					}
					return v65Meter{RX: n}, nil
				},
				basic: func(context.Context) (NetworkSettings, error) { return NetworkSettings{MTU: 1500}, nil },
				dial:  func(context.Context, string, string) (net.Conn, error) { a, b := net.Pipe(); b.Close(); return a, nil },
				routes: v65FakeRoute(func(ctx context.Context, a netip.AddrPort, _ string) (v65RouteProbe, error) {
					calls.Add(1)
					if reason == "interface-budget" {
						wire.Store((60 << 20) + 100)
					} else {
						wire.Store(1)
					}
					<-ctx.Done()
					return v65RouteProbe{Attempted: true}, ctx.Err()
				}),
			}
			wire.Store(100)
			stages, err := w.prepare()
			if err != nil {
				t.Fatal(err)
			}
			worker := v65JobWorker{store: store}
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			worker.run(ctx, "v65-guard-test-01", stages)
			job, err := store.read("v65-guard-test-01")
			want := "0"
			if reason == "interface-budget" {
				want = "62914560"
			}
			if err != nil || job.State != "partial" || job.StopReason != reason || job.StopInterfaceBytes != want || job.Bytes != 0 || calls.Load() != 1 {
				t.Fatalf("guard %s: %#v %v calls=%d", reason, job, err, calls.Load())
			}
			if reason == "interface-budget" && warnings.Load() != 1 {
				t.Fatal("expected one warning")
			}
		})
	}
}
