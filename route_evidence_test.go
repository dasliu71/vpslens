package main

import (
	"net/netip"
	"testing"
)

func TestRouteEvidenceCluesDoNotInventEntranceOrASN(t *testing.T) {
	tr := Trace{At: 10, Reached: true, Hops: []Hop{
		{TTL: 1, Address: "59.43.1.7"}, {TTL: 2, Address: "59.43.2.8"}, {TTL: 3, Address: "59.43.3.9"}, {TTL: 4, Address: "59.43.4.10"}, {TTL: 5, Address: "202.97.1.4", AS: 4134},
	}}
	tr.summarize()
	e := routeEvidence(tr, nil)
	if e.International != "CN2 clues" || e.Access != "163" || e.Entrance != "" || tr.Hops[0].AS != 0 {
		t.Fatalf("unexpected evidence: %+v", e)
	}
	tr.Hops[4] = Hop{TTL: 5, Address: "221.183.1.4", AS: 9808}
	tr.summarize()
	e = routeEvidence(tr, nil)
	if e.International != "CN2 clues" || e.Access != "CMNET" {
		t.Fatal(e)
	}
	tr.Reached = false
	tr.Hops[4] = Hop{TTL: 5, Address: "219.158.1.4", AS: 4837}
	tr.summarize()
	e = routeEvidence(tr, nil)
	if e.Access != "" || tr.Reached {
		t.Fatal(e)
	}
	tr.Hops[1].AS = 4837
	tr.summarize()
	if e := routeEvidence(tr, nil); !e.Conflict || e.International != "" {
		t.Fatal(e)
	}
}

func TestRouteTierRequiresThreeIndependentConsistentPaths(t *testing.T) {
	verified := []EntranceRecord{{Prefix: netip.MustParsePrefix("59.43.11.0/24"), Network: 4809, Location: "synthetic handoff", Source: "synthetic test", Revision: "1"}}
	for _, tc := range []struct {
		asn           uint32
		address, want string
	}{
		{4809, "59.43.1.1", "suspected-cn2-gia"}, {4134, "202.97.1.1", "suspected-cn2-gt"},
	} {
		var paths []routeObservation
		for i, run := range []string{"one", "two", "three"} {
			tr := Trace{At: int64(i + 10), Reached: true, Hops: []Hop{{TTL: 1, Address: tc.address, AS: tc.asn}, {TTL: 2, Address: "59.43.11.1", AS: 4809}, {TTL: 3, Address: "202.97.1.3", AS: 4134}}}
			tr.summarize()
			paths = append(paths, routeObservation{tr, routeEvidence(tr, verified), run, "target", "UDP", "IPv4", "batch", true})
		}
		if got := routeTier(paths); got != tc.want {
			t.Fatalf("%v want %v (%+v)", got, tc.want, paths)
		}
		for _, mutate := range []func(*routeObservation){
			func(v *routeObservation) { v.Direct = false },
			func(v *routeObservation) { v.Target = "other" },
			func(v *routeObservation) { v.Method = "ICMP" },
			func(v *routeObservation) { v.Evidence.Entrance = "" },
			func(v *routeObservation) { v.Run = "one" },
		} {
			altered := append([]routeObservation(nil), paths...)
			mutate(&altered[2])
			if got := routeTier(altered); got != "" {
				t.Fatalf("false tier %s", got)
			}
		}
	}
}

func TestHealthCatalogRejectsUnsafeAndDuplicateTargets(t *testing.T) {
	t1 := HealthTarget{ID: "test-1", Alias: "test", Address: "192.0.2.1", Province: "JX", Carrier: "telecom", Protocol: "tcp", Family: "IPv4", Source: "fixture", Port: 443, VerifiedAt: "2026-01-01T00:00:00Z"}
	cat := HealthCatalog{Version: "fixture", Targets: []HealthTarget{t1}}
	if cat.validate() == nil {
		t.Fatal("documentation address accepted")
	}
	cat.Targets[0].Address = "59.43.1.1"
	if err := cat.validate(); err != nil {
		t.Fatal(err)
	}
	other := cat.Targets[0]
	other.ID = "test-2"
	cat.Targets = append(cat.Targets, other)
	if cat.validate() == nil {
		t.Fatal("duplicate slot accepted")
	}
	if len(healthRegions)*len(healthCarriers) != 93 {
		t.Fatal("invalid matrix")
	}
}
