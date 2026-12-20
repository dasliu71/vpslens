package main

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"testing"
	"time"
)

type standbyFixture struct {
	fail map[string]bool
	seen map[string]int
}

func (m standbyFixture) wireReservation(v65Target, v65TransferLimits) (uint64, error) {
	return 8192, nil
}
func (m standbyFixture) Measure(_ context.Context, t v65Target, d v65Direction, _ v65TransferLimits) (v65TransferSample, error) {
	m.seen[t.ID]++
	if m.fail[t.ID] && d == v65Download {
		return v65TransferSample{}, errors.Join(errV65Sample, errV65IPerfBusy)
	}
	return v65TransferSample{ReceivedBytes: 4096, Direction: d, Duration: time.Second, Connections: 1}, nil
}
func TestV65Standby(t *testing.T) {
	for _, n := range []int{0, 1, 3, 4} {
		inventory := v65WorkflowInventory()
		first := len(inventory) - 14
		for i, j := range []int{0, 1, 2, 6, 7, 8, 9} {
			b := inventory[first+j]
			b.ID = fmt.Sprintf("spare-%d", i)
			b.Address = netip.MustParseAddr(fmt.Sprintf("1.1.4.%d", i+1))
			inventory = append(inventory, b)
		}
		f := standbyFixture{map[string]bool{}, map[string]int{}}
		if n != 0 {
			f.fail["site-00"] = true
		}
		for j := 0; j < n; j++ {
			f.fail[inventory[first+6+j].ID] = true
		}
		w := v65Workflow{plan: v65Plan{Targets: inventory, QuotaRemaining: v65TrialMax + 1, Budget: v65TrialMax, CounterVerified: true}, priority: "JX", reserve: 128 << 20, meter: func() (v65Meter, error) { return v65Meter{}, nil }, warning: func(uint64) {}, basic: func(context.Context) (NetworkSettings, error) { return NetworkSettings{MTU: 1500}, nil }, routes: v65FakeRoute(func(context.Context, netip.AddrPort, string) (v65RouteProbe, error) { panic("unexpected route") }), speed: f, limits: v65TransferLimits{MaxPayload: 8000, MinPayload: 1000, MinDuration: time.Millisecond, Timeout: time.Second * 2}}
		stages, e := w.prepare()
		if e != nil {
			t.Fatal(e)
		}
		backups, failed, ok := 0, 0, 0
		for _, idx := range []int{0, 3, 4} {
			err := stages[idx].Run(context.Background(), func(int, int, uint64) error { return nil }, func(r v65Evidence) error {
				if s := r.Speed; s != nil {
					if s.Backup {
						backups++
					}
					if s.Status == "complete" {
						ok++
					} else {
						failed++
						if s.FailureReason != "server-busy" || s.Upload == nil || s.Download != nil {
							t.Fatal("lost partial evidence")
						}
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		if ok != 14 || failed != len(f.fail) || backups != failed || len(f.seen) != 14+failed || f.seen["spare-1"] != 0 || f.seen["spare-2"] != 0 {
			t.Fatalf("%d valid %d failures %d reserves %v", ok, failed, backups, f.seen)
		}
	}
}
