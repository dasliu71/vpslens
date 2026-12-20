package main

import (
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"time"
)

var errV65IPerfBusy = errors.New("iperf3 server reported busy")
var errV65IPerfConnect = errors.New("iperf3 connection failed")
var errV65IPerfReset = errors.New("iperf3 connection reset")
var errV65IPerfPeer = errors.New("iperf3 reported a peer or protocol error")
var errV65IPerfMetadata = errors.New("iperf3 result did not match pinned settings")
var errV65IPerfSample = errors.New("iperf3 did not return valid sample counters")
var errV65IPerfJSON = errors.New("iperf3 result was not valid JSON")

// Only a closed set of causes leaves this function. Never forward a tool's
// error text: some versions put addresses or peer-controlled text in it.
func v65IPerfReportedError(raw []byte) error {
	if len(raw) == 0 || len(raw) > 1<<20 {
		return nil
	}
	var result struct{ Error string }
	if json.Unmarshal(raw, &result) != nil || result.Error == "" {
		return nil
	}
	msg := strings.ToLower(strings.TrimSpace(result.Error))
	switch {
	case msg == "the server is busy running a test. try again later":
		return errV65IPerfBusy
	case strings.HasSuffix(msg, ": connection reset by peer"):
		return errV65IPerfReset
	case msg == "unable to connect to server" || strings.HasPrefix(msg, "unable to connect to server:"):
		return errV65IPerfConnect
	default:
		return errV65IPerfPeer
	}
}

// Decode iPerf3 JSON from an independently vetted runner. No tool output,
// cookies, server text or endpoint addresses are returned to the caller.
func v65DecodeIPerf(raw []byte, t v65Target, direction v65Direction, limit v65TransferLimits) (v65TransferSample, error) {
	return v65DecodeIPerfPhase(raw, t, direction, limit, false)
}

// A warm-up is not an effective receive sample. Some servers report zero
// received bytes for short finite transfers even though the client sent
// payload. Accept this observation only for warm-up; the caller additionally
// verifies the actual sender byte count and deducts it from the budget.
func v65DecodeIPerfPhase(raw []byte, t v65Target, direction v65Direction, limit v65TransferLimits, warmup bool) (v65TransferSample, error) {
	if len(raw) == 0 || len(raw) > 1<<20 || (direction != v65Upload && direction != v65Download) {
		return v65TransferSample{}, errV65IPerfJSON
	}
	var result struct {
		Error string
		Start struct {
			Connected []struct {
				RemoteHost string `json:"remote_host"`
				RemotePort uint16 `json:"remote_port"`
			}
			TestStart struct {
				Protocol   string
				Reverse    *int
				NumStreams int `json:"num_streams"`
				Omit       int
			} `json:"test_start"`
		}
		End struct {
			Received *struct {
				Bytes   uint64
				Seconds float64
			} `json:"sum_received"`
			Sent struct{ Retransmits *uint64 } `json:"sum_sent"`
		}
	}
	if json.Unmarshal(raw, &result) != nil {
		return v65TransferSample{}, errV65IPerfJSON
	}
	if result.Error != "" {
		return v65TransferSample{}, v65IPerfReportedError(raw)
	}
	options := result.Start.TestStart
	reverse := 0
	if direction == v65Download {
		reverse = 1
	}
	if options.Protocol != "TCP" || options.Reverse == nil || *options.Reverse != reverse || options.Omit != 0 ||
		options.NumStreams != 1 || len(result.Start.Connected) != 1 {
		return v65TransferSample{}, errV65IPerfMetadata
	}
	peer := result.Start.Connected[0]
	addr, err := netip.ParseAddr(peer.RemoteHost)
	if err != nil || addr != t.Address || peer.RemotePort != t.Port {
		return v65TransferSample{}, errV65IPerfMetadata
	}
	received := result.End.Received
	if received == nil || received.Bytes > limit.MaxPayload ||
		received.Seconds < 0 || received.Seconds > limit.Timeout.Seconds() ||
		(!warmup && (received.Bytes == 0 || received.Bytes < limit.MinPayload ||
			received.Seconds <= 0 || received.Seconds < limit.MinDuration.Seconds())) {
		return v65TransferSample{}, errV65IPerfSample
	}
	return v65TransferSample{
		Direction: direction, ReceivedBytes: received.Bytes, Duration: time.Duration(received.Seconds * float64(time.Second)),
		Connections: len(result.Start.Connected), Retransmissions: result.End.Sent.Retransmits,
	}, nil
}
