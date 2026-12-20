package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/netip"
	"testing"
	"time"
)

func v65ApprovalFixture(now time.Time) v65Approval {
	a := v65Approval{Schema: 3, PriorityProvince: "JX", EgressInterface: "eth0", NetworkApproved: true, EgressCounterVerified: true}
	record := func(t v65Target) v65ApprovalTarget {
		protocol := append([]string{}, t.Protocols...)

		return v65ApprovalTarget{ID: t.ID, Kind: t.Kind, Province: t.Province, Carrier: t.Carrier, Address: t.Address, Port: t.Port,
			Protocols: protocol, OperatorURL: "https://example.com/network", PermissionURL: "https://example.com/fixture-only", VerifiedOn: now.Add(-time.Hour)}
	}
	for _, entry := range v65WorkflowInventory() {
		a.Measurements = append(a.Measurements, record(entry))
	}
	a.PacketEcho = record(v65Target{ID: "echo-fixture", Kind: "udp-echo", Address: netip.MustParseAddr("1.1.4.1"), Port: 20001, Protocols: []string{"udp-echo-1400"}})
	return a
}

func TestV65ApprovalDoesNotTreatMissingOrStalePermissionsAsReady(t *testing.T) {
	now := time.Now().UTC()
	good := v65ApprovalFixture(now)
	for _, fixture := range []struct {
		name   string
		mutate func(*v65Approval)
	}{
		{"complete synthetic receipt", nil},

		{"unapproved echo", func(a *v65Approval) { a.PacketEcho.PermissionURL = "" }},
		{"loopback echo", func(a *v65Approval) { a.PacketEcho.Address = netip.MustParseAddr("127.0.0.1") }},
		{"credential in proof", func(a *v65Approval) { a.Measurements[0].PermissionURL = "https://user:pw@example.com/evidence" }},
		{"real scope differs", func(a *v65Approval) { a.Measurements[0].Protocols = []string{"udp"} }},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			a := good
			a.Measurements = append([]v65ApprovalTarget(nil), good.Measurements...)
			if fixture.mutate != nil {
				fixture.mutate(&a)
			}
			b, e := json.Marshal(a)
			if e != nil {
				t.Fatal(e)
			}
			_, e = v65ReadLocalApproval(bytes.NewReader(b), now)
			if fixture.mutate == nil && e != nil || fixture.mutate != nil && !errors.Is(e, errV65Approval) {
				t.Fatalf("unexpected result %v", e)
			}
		})
	}
}

func TestV65InterfaceCeilingRequiresBoundedLocalOverride(t *testing.T) {
	now := time.Now().UTC()
	a := v65ApprovalFixture(now)
	for _, limit := range []uint64{0, 95, 96, 128, 256, 257, ^uint64(0)} {
		a.InterfaceGuardMiB = limit
		valid := limit == 0 || limit >= 96 && limit <= 256
		if a.valid(now) != valid {
			t.Fatalf("limit %d accepted=%v, want %v", limit, a.valid(now), valid)
		}
		if valid {
			want := limit << 20
			if limit == 0 {
				want = v65DiagnosticLimit
			}
			if a.plan().Budget != want {
				t.Fatalf("limit %d, plan got %d", limit, a.plan().Budget)
			}
		}
	}
}
