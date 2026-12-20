//go:build linux

package main

import (
	"errors"
	"golang.org/x/sys/unix"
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
	iface, err := v65MeterInterface(name)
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
		current, err := v65MeterInterface(name)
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

// The packaged service restricts socket families. On systems without
// AF_NETLINK, use the selected interface's read-only sysfs attributes and
// primary IPv4 address. A different source still fails admission.
func v65MeterInterface(name string) (*net.Interface, error) {
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name {
		return nil, errV65Meter
	}
	if i, e := net.InterfaceByName(name); e == nil {
		return i, nil
	}
	return v65SysInterface(name)
}
func v65SysInterface(name string) (*net.Interface, error) {
	read := func(k string) string {
		b, _ := os.ReadFile(filepath.Join("/sys/class/net", name, k))
		return strings.TrimSpace(string(b))
	}
	idx, e := strconv.Atoi(read("ifindex"))
	if e != nil || idx < 1 {
		return nil, errV65Meter
	}
	mtu, e := strconv.Atoi(read("mtu"))
	if e != nil || mtu < 576 {
		return nil, errV65Meter
	}
	flags, e := strconv.ParseUint(read("flags"), 0, 32)
	if e != nil || flags&unix.IFF_UP == 0 || flags&unix.IFF_LOOPBACK != 0 {
		return nil, errV65Meter
	}
	mac, e := net.ParseMAC(read("address"))
	if e != nil {
		return nil, errV65Meter
	}
	return &net.Interface{Name: name, Index: idx, MTU: mtu, HardwareAddr: mac, Flags: net.FlagUp}, nil
}
func v65InterfaceIPv4(name string) (net.IP, error) {
	fd, e := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if e != nil {
		return nil, e
	}
	defer unix.Close(fd)
	q, e := unix.NewIfreq(name)
	if e != nil {
		return nil, e
	}
	if e = unix.IoctlIfreq(fd, unix.SIOCGIFADDR, q); e != nil {
		return nil, e
	}
	b, e := q.Inet4Addr()
	return net.IP(b), e
}
