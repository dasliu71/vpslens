//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const v65LargePacketSize = 1400
const v65LargeUDPBody = v65LargePacketSize - 20 - 8

var errV65PacketApproval = errors.New("no approved IPv4 UDP large-packet target for large-packet check")

func v65WANPacket(ctx context.Context, target v65Target) (v65PacketEvidence, error) {
	if !target.Address.Is4() || !publicIP(target.Address) || target.Port == 0 ||
		strings.TrimSpace(target.ID) == "" || strings.TrimSpace(target.PermissionEvidence) == "" ||
		strings.TrimSpace(target.OperatorEvidence) == "" || target.CheckedAt.IsZero() {
		return v65PacketEvidence{}, errV65PacketApproval
	}
	dest := netip.AddrPortFrom(target.Address, target.Port)
	switch {
	case target.Kind == "udp-echo" && slices.Equal(target.Protocols, []string{"udp-echo-1400"}):
		return v65UDPEcho1400(ctx, dest)
	case target.Kind == "udp-pmtu" && slices.Equal(target.Protocols, []string{"udp-pmtu-1400"}):
		return v65UDPPMTU1400(ctx, dest)
	default:
		return v65PacketEvidence{}, errV65PacketApproval
	}
}

// Only a matched code 3 ICMP port-unreachable from the pinned destination
// counts. It is not an application echo, a TCP measurement or evidence of
// how large the return-path MTU is.
func v65UDPPMTU1400(ctx context.Context, dest netip.AddrPort) (v65PacketEvidence, error) {
	proof := v65PacketEvidence{Protocol: "UDP/IPv4", IPv4Bytes: v65LargePacketSize, PayloadBytes: v65LargeUDPBody,
		Loopback: dest.Addr().IsLoopback(), Status: "unconfirmed"}
	if ctx == nil || !dest.Addr().Is4() || dest.Port() == 0 {
		return proof, errV65PacketApproval
	}
	run, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	result, e := v65UDPErrorQueueProbe(run, dest, 64, 64, v65LargeUDPBody, true)
	proof.DontFragment = result.Attempted
	if e != nil {
		if errors.Is(e, unix.EMSGSIZE) {
			proof.Status = "pmtu-too-small"
		}
		return proof, e
	}
	if !result.DestinationConfirmed {
		return proof, errors.New("no matched destination error for large datagram")
	}
	proof.ExactPortUnreachable = true
	proof.Status = "target-port-unreachable"
	return proof, nil
}

// This is an application echo check, not TCP connect, MTR SYN, or a claim
// about all paths. DF is enforced on the local IPv4 datagram. An exact echo
// proves that the remote service handled the full payload; it does not prove
// how the remote endpoint fragmented the return datagram.
func v65UDPEcho1400(ctx context.Context, dest netip.AddrPort) (v65PacketEvidence, error) {
	evidence := v65PacketEvidence{Protocol: "UDP/IPv4", IPv4Bytes: v65LargePacketSize, PayloadBytes: v65LargeUDPBody,
		Loopback: dest.Addr().IsLoopback(), Status: "unavailable"}
	if ctx == nil || !dest.Addr().Is4() || dest.Port() == 0 {
		return evidence, errV65PacketApproval
	}
	run, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	dial := net.Dialer{Control: func(_, _ string, c syscall.RawConn) error {
		var sockErr error
		if e := c.Control(func(fd uintptr) {
			sockErr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_MTU_DISCOVER, unix.IP_PMTUDISC_DO)
			if sockErr != nil {
				return
			}
			mode, e := unix.GetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_MTU_DISCOVER)
			if e != nil || mode != unix.IP_PMTUDISC_DO {
				sockErr = errors.New("cannot verify IPv4 DF policy")
			}
		}); e != nil {
			return e
		}
		return sockErr
	}}
	conn, e := dial.DialContext(run, "udp4", dest.String())
	if e != nil {
		return evidence, errors.New("cannot establish nonfragmenting UDP test socket")
	}
	defer conn.Close()
	evidence.DontFragment = true
	deadline, _ := run.Deadline()
	if e = conn.SetDeadline(deadline); e != nil {
		return evidence, errors.New("cannot bound UDP test deadline")
	}
	stop := context.AfterFunc(run, func() { _ = conn.Close() })
	defer stop()
	req := make([]byte, v65LargeUDPBody)
	if _, e = rand.Read(req); e != nil {
		return evidence, errors.New("cannot create fresh UDP echo payload")
	}
	n, e := conn.Write(req)
	if e != nil || n != len(req) {
		if errors.Is(e, unix.EMSGSIZE) {
			evidence.Status = "pmtu-too-small"
		}
		if run.Err() != nil {
			return evidence, run.Err()
		}
		return evidence, errors.New("full-size nonfragmenting IPv4 datagram was not sent")
	}
	resp := make([]byte, len(req)+1)
	n, e = conn.Read(resp)
	if e != nil {
		if run.Err() != nil {
			return evidence, run.Err()
		}
		evidence.Status = "unconfirmed"
		return evidence, errors.New("no usable echo for full-size IPv4 UDP datagram")
	}
	if n != len(req) || !bytes.Equal(req, resp[:n]) {
		evidence.Status = "mismatched-echo"
		return evidence, errors.New("received echo did not match the full IPv4 UDP payload")
	}
	evidence.ExactEcho = true
	evidence.Status = "echo-reached"
	return evidence, nil
}
