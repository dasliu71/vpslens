package main

import (
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestV65PreflightEmptyNeverPasses(t *testing.T) {
	p := v65Plan{Budget: v65TrialMax}
	if n := len(p.readiness("JX")); n != 31 {
		t.Fatal(n, p.readiness("JX"))
	}
}
func TestV65PreflightDuplicateAndUnapprovedAreNotCoverage(t *testing.T) {
	t0 := v65Target{ID: "fixture", Kind: "latency", Province: "JX", Carrier: "telecom", Address: netip.MustParseAddr("203.0.113.10"), Port: 443, Protocols: []string{"tcp-connect"}, CheckedAt: time.Now()}
	p := v65Plan{CounterVerified: true, Budget: v65TrialMax, QuotaRemaining: v65TrialMax, Targets: []v65Target{t0}}
	if out := strings.Join(p.readiness("JX"), ";"); !strings.Contains(out, "unverified or duplicate target") || !strings.Contains(out, "missing latency: JX/telecom") {
		t.Fatal(out)
	}
}

func TestV65PreflightFollowsChangedPriorityWithoutRepeatingProvinces(t *testing.T) {
	old := v65WorkflowInventory()
	updated := make([]v65Target, 0, len(old))
	for _, item := range old {
		if item.Province == "JX" {
			switch item.Kind {
			case "latency":
				item.Province = "JS"
			case "route":
				item.Province = "ZJ"
			}
		}
		updated = append(updated, item)
	}
	p := v65Plan{CounterVerified: true, Budget: v65TrialMax, QuotaRemaining: v65TrialMax, Targets: updated}
	if gaps := p.readiness("BJ"); len(gaps) != 0 {
		t.Fatalf("new priority should admit corresponding inventory: %v", gaps)
	}
	arr, e := v65LatencyTargets("BJ", updated)
	if e != nil || len(arr) != 18 || arr[0].Province != "BJ" {
		t.Fatalf("new priority not applied: %v", e)
	}
}
