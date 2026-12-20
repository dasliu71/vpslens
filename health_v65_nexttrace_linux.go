//go:build linux

package main

import (
	"context"
	"encoding/hex"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const v65NextTraceCommit = "c720017216b961111e36c366dde7bfb1a906c939"

var errV65TracePrivilege = errors.New("current unprivileged service cannot open required route probe sockets")
var errV65TraceFile = errors.New("unverified NextTrace installation")

type v65NextTraceInstall struct {
	Path, SHA256, SourceCommit, ProvenanceURL string
}

type v65NextTraceRunner struct {
	approved    map[v65TraceEndpoint]bool
	invoke      func(context.Context, int, ...string) ([]byte, error)
	socketReady func() error
}

type v65TraceEndpoint struct {
	addr     netip.AddrPort
	protocol string
}

func v65RouteSocketPreflight() error {
	if os.Geteuid() == 0 {
		return errV65TracePrivilege
	}
	// Only open/close sockets; this does not send packets or add capability.
	for _, p := range []int{unix.IPPROTO_TCP, unix.IPPROTO_UDP, unix.IPPROTO_ICMP} {
		fd, e := unix.Socket(unix.AF_INET, unix.SOCK_RAW|unix.SOCK_CLOEXEC, p)
		if e != nil {
			return errV65TracePrivilege
		}
		_ = unix.Close(fd)
	}
	return nil
}

func newV65NextTraceRunner(cfg v65NextTraceInstall, targets []v65Target, priority string) (*v65NextTraceRunner, error) {
	data, e := hex.DecodeString(cfg.SHA256)
	if e != nil || len(data) != 32 || !filepath.IsAbs(cfg.Path) || cfg.SourceCommit != v65NextTraceCommit ||
		!v65EvidenceReference(cfg.ProvenanceURL) {
		return nil, errV65TraceFile
	}
	// Reuse the established finite ELF verifier and process limiter.
	// Its version string is not consulted by invoke; NextTrace provenance is
	// the independently verified digest at the exact source commit above.
	executable := &v65ProbeExecutable{path: cfg.Path, digest: data}
	if executable.verify() != nil {
		return nil, errV65TraceFile
	}
	if e = v65RouteSocketPreflight(); e != nil {
		return nil, e
	}
	pinned, e := v65RouteTargets(priority, targets)
	if e != nil {
		return nil, e
	}
	policy := map[v65TraceEndpoint]bool{}
	for _, p := range pinned {
		for _, protocol := range []string{"tcp", "udp"} {
			policy[v65TraceEndpoint{netip.AddrPortFrom(p.Address, p.routePort(protocol)), protocol}] = true
		}
	}
	return &v65NextTraceRunner{approved: policy, invoke: executable.invoke, socketReady: v65RouteSocketPreflight}, nil
}

func (a *v65NextTraceRunner) Trace(ctx context.Context, dest netip.AddrPort, protocol string) (v65RouteProbe, error) {
	if a == nil || a.invoke == nil || a.socketReady == nil || ctx == nil || !a.approved[v65TraceEndpoint{dest, protocol}] ||
		!publicIP(dest.Addr()) || !dest.Addr().Is4() || dest.Port() == 0 ||
		!slices.Contains([]string{"tcp", "udp"}, protocol) {
		return v65RouteProbe{}, errV65TraceFile
	}
	if e := a.socketReady(); e != nil {
		return v65RouteProbe{}, e
	}
	args := []string{"-4", "-M", "-n", "-e", "-d", "disable-geoip", "--json", "-m", "24", "-q", "1", "--max-attempts", "1",
		"--parallel-requests", "1", "--timeout", "950", "-i", "150", "-p", strconv.Itoa(int(dest.Port()))}
	if protocol == "tcp" {
		args = append(args, "-T")
	} else {
		args = append(args, "-U")
	}
	// A numeric IPv4 and a cleared environment prevent provider flags,
	// DNS names and user inputs being used as command arguments.
	args = append(args, dest.Addr().String())
	run, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	raw, e := a.invoke(run, 1<<20, args...)
	if e != nil {
		return v65RouteProbe{}, e
	}
	if strings.TrimSpace(string(raw)) == "" {
		return v65RouteProbe{}, errV65TraceFile
	}
	return v65NextTraceJSON(raw, dest.Addr(), protocol)
}
