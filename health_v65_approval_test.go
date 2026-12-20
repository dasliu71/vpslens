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
	a := v65Approval{Schema: 1, PriorityProvince: "JX", EgressInterface: "eth0", NetworkApproved: true, EgressCounterVerified: true,
		VerifiedOn: now.Add(-time.Minute), Expires: now.Add(time.Hour), QuotaRemaining: v65TrialMax * 2, BidirectionalLimit: v65TrialMax, StopReserve: 128 << 20}
	record := func(t v65Target) v65ApprovalTarget {
		protocol := append([]string{}, t.Protocols...)
		if t.Kind == "domestic" || t.Kind == "international" {
			protocol = append(protocol, "iperf3")
		}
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
		{"stale egress", func(a *v65Approval) { a.VerifiedOn = now.Add(-3 * time.Hour) }},
		{"unknown remaining data", func(a *v65Approval) { a.QuotaRemaining = 0 }},
		{"unapproved echo", func(a *v65Approval) { a.PacketEcho.PermissionURL = "" }},
		{"loopback echo", func(a *v65Approval) { a.PacketEcho.Address = netip.MustParseAddr("127.0.0.1") }},
		{"credential in proof", func(a *v65Approval) { a.Measurements[0].PermissionURL = "https://user:pw@example.com/evidence" }},
		{"real scope differs", func(a *v65Approval) { a.Measurements[30].Protocols = []string{"download", "iperf3"} }},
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

func TestV65DomesticWaiverKeepsInternationalAndAllRouteSlots(t *testing.T) {
	now := time.Now()
	a := v65ApprovalFixture(now)
	trimmed := a.Measurements[:0]
	for _, x := range a.Measurements {
		if x.Kind != "domestic" {
			trimmed = append(trimmed, x)
		}
	}
	a.Measurements = trimmed
	if a.valid(now) {
		t.Fatal("strict plan unexpectedly omitted mainland stations")
	}
	a.DomesticOptional = true
	if !a.valid(now) {
		t.Fatal("an explicit mainland-only waiver should admit the remaining targets")
	}
	a.Measurements = a.Measurements[:len(a.Measurements)-1]
	if a.valid(now) {
		t.Fatal("domestic waiver incorrectly waived an international station")
	}
}
