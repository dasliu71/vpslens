//go:build linux

package main

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
)

func TestV65NextTraceRunnerUsesFixedFlagsAndExistingPrivilege(t *testing.T) {
	target := netip.MustParseAddrPort("1.1.1.1:443")
	check := false
	calls := 0
	adapter := v65NextTraceRunner{approved: map[v65TraceEndpoint]bool{{target, "tcp"}: true},
		socketReady: func() error {
			if !check {
				return errV65TracePrivilege
			}
			return nil
		},
		invoke: func(_ context.Context, _ int, argv ...string) ([]byte, error) {
			calls++
			for _, want := range []string{"-4", "-M", "-n", "-e", "disable-geoip", "--json", "-T", "443", "1.1.1.1"} {
				if !slices.Contains(argv, want) {
					t.Errorf("missing hardened NextTrace argument %q", want)
				}
			}
			if slices.Contains(argv, "-U") {
				t.Error("TCP request accidentally used UDP")
			}
			return []byte(`{"Hops":[[{"Success":true,"Address":{"IP":"1.1.1.1"},"TTL":1,"RTT":1200000}]],"StopReason":{"hop":1,"reason":"destination_reached"}}`), nil
		},
	}
	_, e := adapter.Trace(context.Background(), target, "tcp")
	if !errors.Is(e, errV65TracePrivilege) || calls != 0 {
		t.Fatalf("unprivileged invocation not blocked: %v %d", e, calls)
	}
	check = true
	_, e = adapter.Trace(context.Background(), netip.MustParseAddrPort("1.1.1.1:80"), "tcp")
	if e == nil || calls != 0 {
		t.Fatalf("unapproved port not blocked: %v %d", e, calls)
	}
	if _, e = adapter.Trace(context.Background(), target, "udp"); e == nil || calls != 0 {
		t.Fatalf("protocol not authorized for that port: %v %d", e, calls)
	}
	route, e := adapter.Trace(context.Background(), target, "tcp")
	if e != nil || calls != 1 || !route.DestinationConfirmed {
		t.Fatalf("fixed fixture command did not return recognized result: %+v %v %d", route, e, calls)
	}
}
