package main

import (
	"encoding/json"
	"errors"
	"net/netip"
	"time"
)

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
	rejected := errors.New("iperf3 did not return a valid in-budget TCP sample")
	if len(raw) == 0 || len(raw) > 1<<20 || (direction != v65Upload && direction != v65Download) {
		return v65TransferSample{}, rejected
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
	if json.Unmarshal(raw, &result) != nil || result.Error != "" {
		return v65TransferSample{}, rejected
	}
	options := result.Start.TestStart
	reverse := 0
	if direction == v65Download {
		reverse = 1
	}
	if options.Protocol != "TCP" || options.Reverse == nil || *options.Reverse != reverse || options.Omit != 0 ||
		options.NumStreams != 1 || len(result.Start.Connected) != 1 {
		return v65TransferSample{}, rejected
	}
	peer := result.Start.Connected[0]
	addr, err := netip.ParseAddr(peer.RemoteHost)
	if err != nil || addr != t.Address || peer.RemotePort != t.Port {
		return v65TransferSample{}, rejected
	}
	received := result.End.Received
	if received == nil || received.Bytes > limit.MaxPayload ||
		received.Seconds < 0 || received.Seconds > limit.Timeout.Seconds() ||
		(!warmup && (received.Bytes == 0 || received.Bytes < limit.MinPayload ||
			received.Seconds <= 0 || received.Seconds < limit.MinDuration.Seconds())) {
		return v65TransferSample{}, rejected
	}
	return v65TransferSample{
		Direction: direction, ReceivedBytes: received.Bytes, Duration: time.Duration(received.Seconds * float64(time.Second)),
		Connections: len(result.Start.Connected), Retransmissions: result.End.Sent.Retransmits,
	}, nil
}
