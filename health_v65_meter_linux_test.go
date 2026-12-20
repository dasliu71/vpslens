//go:build linux

package main

import "testing"

func TestV65MeterRejectsUnusableInterfaces(t *testing.T) {
	for _, name := range []string{"", "lo", "../eth0", ".", "..", "missing000"} {
		if _, err := v65InterfaceMeter(name); err == nil {
			t.Errorf("admitted unusable interface %q", name)
		}
	}
}
