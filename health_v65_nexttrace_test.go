package main

import (
	"net/netip"
	"strings"
	"testing"
)

func TestV65NextTraceStructuredEvidenceWithoutInferredArrival(t *testing.T) {
	const fixture = `{"Hops":[[{"Success":true,"Address":{"IP":"59.43.1.2","Zone":""},"Hostname":"not-trusted.example","TTL":1,"RTT":1200000}],
	[{"Success":false,"Address":null,"TTL":2,"RTT":0}],
	[{"Success":true,"Address":{"IP":"1.1.1.1","Zone":""},"TTL":3,"RTT":2300000}]],
	"StopReason":{"hop":3,"reason":"destination_reached"},"TraceMapUrl":""}`
	ip := netip.MustParseAddr("1.1.1.1")
	got, e := v65NextTraceJSON([]byte(fixture), ip, "tcp")
	if e != nil || !got.Attempted || !got.DestinationConfirmed || len(got.Hops) != 2 || *got.Hops[0].MS != 1.2 {
		t.Fatalf("numeric probe evidence: %+v, %v", got, e)
	}
	raw := strings.Replace(fixture, "destination_reached", "max_hops", 1)
	got, e = v65NextTraceJSON([]byte(raw), ip, "udp")
	if e != nil || got.DestinationConfirmed {
		t.Fatalf("address coincidence was accepted as UDP arrival: %+v, %v", got, e)
	}
	for _, bad := range []string{
		strings.Replace(fixture, "1.1.1.1", "1.1.1.2", 1),
		strings.Replace(fixture, `"TraceMapUrl":""`, `"TraceMapUrl":"not-empty"`, 1),
		strings.Replace(fixture, `"TTL":3`, `"TTL":2`, 1),
		fixture + " {}",
	} {
		if _, e = v65NextTraceJSON([]byte(bad), ip, "tcp"); e == nil {
			t.Fatal("accepted invalid route evidence")
		}
	}
}
