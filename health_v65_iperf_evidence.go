package main

import "time"

// Numeric summaries only. Actual transferred bytes and a paced application
// rate are not a billing counter or a claim about unpaced peak capacity.
type v65IPerfEvidence struct {
	BackupPortUsed                              bool `json:",omitempty"`
	WireBytes                                   uint64
	ToolVersion                                 string
	PacingBPS                                   uint64
	WarmupRequested, WarmupReceived, WarmupSent uint64
	WarmupDuration                              time.Duration
	SampleRequested, SampleSent                 uint64
	LoadedSenderMeanRTTMilliseconds             *float64 `json:",omitempty"`
	// When missing, never substitute TCP handshake latency for loaded RTT.
	LoadedRTTUnavailable string `json:",omitempty"`
	IdleRTTUnavailable   string
}
