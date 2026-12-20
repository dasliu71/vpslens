package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestV65PhaseRetry(t *testing.T) {
	for _, tc := range []struct {
		name    string
		first   error
		counter uint64
		calls   int
		want    error
	}{
		{"busy", errV65IPerfBusy, 300, 2, nil}, {"reset", errV65IPerfReset, 500, 2, nil},
		{"partial", errV65IPerfReset, 10000, 1, errV65IPerfReset}, {"invalid", errV65IPerfJSON, 0, 1, errV65IPerfJSON},
		{"reserve", errV65IPerfBusy, 7000, 1, errV65SiteCap}, {"meter", errV65IPerfBusy, 300, 1, errV65SiteMeter},
		{"cancel", errV65IPerfReset, 500, 1, context.Canceled}, {"consumed", errV65IPerfBusy, 300, 1, errV65IPerfBusy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			n := 0
			used := tc.name == "consumed"
			read := func() (v65Meter, error) {
				if n == 0 {
					return v65Meter{}, nil
				}
				if tc.name == "meter" {
					return v65Meter{}, errV65Meter
				}
				return v65Meter{TX: tc.counter}, nil
			}
			call := func() ([]byte, error) {
				n++
				if tc.name == "cancel" {
					cancel()
				}
				if n == 1 {
					return nil, tc.first
				}
				return []byte("ok"), nil
			}
			_, err := v65PhaseCall(ctx, &used, v65Meter{}, v65IPerfSite{MaxWireBytes: 20000, StopReserve: 2000}, 12000, read, time.Millisecond, call)
			if n != tc.calls || !errors.Is(err, tc.want) || n == 2 && !used {
				t.Fatalf("calls %d err %v used %t", n, err, used)
			}
		})
	}
}

func TestV65StrictCoverageAndBackupApproval(t *testing.T) {
	now := time.Now()
	a := v65ApprovalFixture(now)
	a.DomesticOptional = true
	if e := v65StrictInventory(a); e != nil {
		t.Fatal(e)
	}
	target := &a.Measurements[30]
	for _, bad := range []uint16{443, target.Port} {
		target.BackupPort = bad
		if a.valid(now) {
			t.Fatal("accepted invalid port")
		}
	}
	target.BackupPort = 5206
	if !a.valid(now) || target.target().BackupPort != 5206 {
		t.Fatal("lost explicit fallback")
	}
	a.Measurements[0].BackupPort = 5206
	if a.valid(now) {
		t.Fatal("port on latency target")
	}
	a.Measurements[0].BackupPort = 0
	a.Measurements = append(a.Measurements[:30], a.Measurements[36:]...)
	if !a.valid(now) || v65StrictInventory(a) == nil {
		t.Fatal("partial inventory passed strict release check")
	}
}
