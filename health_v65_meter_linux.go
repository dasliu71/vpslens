//go:build linux

package main

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var errV65Meter = errors.New("cannot identify or read stable egress interface counters")

// The operator must establish that the named interface accounts for the
// trial's actual paths. The helper deliberately does not guess from MTU,
// interface order, or traffic history.
func v65InterfaceMeter(name string) (func() (v65Meter, error), error) {
	if name == "" || filepath.Base(name) != name || strings.ContainsAny(name, "/\\\x00") || name == "." || name == ".." {
		return nil, errV65Meter
	}
	iface, err := net.InterfaceByName(name)
	if err != nil || !v65MeterInterfaceUp(iface) {
		return nil, errV65Meter
	}
	readCounter := func(dir string) (uint64, error) {
		data, err := os.ReadFile(filepath.Join("/sys/class/net", name, "statistics", dir+"_bytes"))
		if err != nil || len(data) > 32 {
			return 0, errV65Meter
		}
		value, err := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
		if err != nil {
			return 0, errV65Meter
		}
		return value, nil
	}
	read := func() (v65Meter, error) {
		current, err := net.InterfaceByName(name)
		if err != nil || !v65MeterInterfaceUp(current) || current.Index != iface.Index || current.HardwareAddr.String() != iface.HardwareAddr.String() {
			return v65Meter{}, errV65Meter
		}
		rx, err := readCounter("rx")
		if err != nil {
			return v65Meter{}, err
		}
		tx, err := readCounter("tx")
		if err != nil {
			return v65Meter{}, err
		}
		return v65Meter{RX: rx, TX: tx}, nil
	}
	if _, err = read(); err != nil {
		return nil, err
	}
	return read, nil
}

func v65MeterInterfaceUp(i *net.Interface) bool {
	return i != nil && i.Flags&net.FlagUp != 0 && i.Flags&net.FlagLoopback == 0
}
