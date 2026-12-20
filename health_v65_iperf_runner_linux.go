//go:build linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"time"
)

// Policy is private, operator-verified input, not accepted on the HTTP API.
// Site wire policy covers BOTH directions of the interface DURING each leg.
// The total 10 GB trial gate remains completely separate and active.
type v65IPerfSite struct {
	ID                                      string
	Address                                 netip.AddrPort
	PacingBPS, SampleRequest, WarmupRequest uint64
	MaxWireBytes, StopReserve               uint64
	PermissionEvidence                      string
}

type v65IPerfAdapter struct {
	Tool  *v65IPerfTool
	Sites map[string]v65IPerfSite
	Meter func() (v65Meter, error)
}

var errV65IPerfPolicy = errors.New("missing bounded iperf3 site policy")

const v65IPerfBlock uint64 = 16 << 10

func (a *v65IPerfAdapter) wireReservation(t v65Target, l v65TransferLimits) (uint64, error) {
	if a == nil || !t.bandwidthApproved() || !slices.Contains(t.Protocols, "iperf3") {
		return 0, errV65IPerfPolicy
	}
	p, ok := a.Sites[t.ID]
	if !ok || !p.valid(l) || p.PermissionEvidence == "" || p.PermissionEvidence != t.PermissionEvidence || p.ID != t.ID || p.Address != netip.AddrPortFrom(t.Address, t.Port) {
		return 0, errV65IPerfPolicy
	}
	return p.MaxWireBytes, nil
}

func (a *v65IPerfAdapter) Measure(ctx context.Context, t v65Target, d v65Direction, l v65TransferLimits) (v65TransferSample, error) {
	if _, err := a.wireReservation(t, l); err != nil {
		return v65TransferSample{}, err
	}
	return a.measurePinned(ctx, t, a.Sites[t.ID], d, l)
}

func (s v65IPerfSite) valid(l v65TransferLimits) bool {
	// Restrict payload and pacing even if a local directory is inaccurate;
	// leave independent room for reverse-mode queueing, control and overhead.
	if !s.Address.IsValid() || !s.Address.Addr().Is4() || s.Address.Port() == 0 ||
		s.PacingBPS < 128000 || s.PacingBPS > 1_000_000_000 || s.SampleRequest < v65IPerfBlock*2 ||
		s.WarmupRequest < v65IPerfBlock*2 || s.WarmupRequest > 8<<20 || s.SampleRequest > 512<<20 ||
		s.SampleRequest%v65IPerfBlock != 0 || s.WarmupRequest%v65IPerfBlock != 0 ||
		l.MinPayload == 0 || s.SampleRequest < l.MinPayload || l.MinDuration <= 0 || l.Timeout <= l.MinDuration || l.Timeout > time.Minute ||
		l.MaxPayload < s.WarmupRequest+s.SampleRequest+2*v65IPerfBlock || l.MaxPayload > 1<<30 ||
		s.MaxWireBytes <= l.MaxPayload || s.MaxWireBytes > v65TrialMax || s.StopReserve >= s.MaxWireBytes ||
		s.StopReserve < s.PacingBPS/8/2+64*1024 || s.MaxWireBytes-s.StopReserve < l.MaxPayload {
		return false
	}
	nominal := time.Duration(float64(s.SampleRequest) * 8 / float64(s.PacingBPS) * float64(time.Second))
	return nominal >= l.MinDuration && nominal < l.Timeout
}

// Both the fixture and real path use this exact finite-size execution path.
// Only Measure() is part of the adapter interface; it disallows unapproved,
// private, or loopback targets. The package's integration test uses a loopback
// endpoint without relaxing the production target checks.
func (a *v65IPerfAdapter) measurePinned(ctx context.Context, t v65Target, p v65IPerfSite, d v65Direction, l v65TransferLimits) (v65TransferSample, error) {
	if ctx == nil || a == nil || a.Tool == nil || a.Meter == nil || !p.valid(l) ||
		p.Address != netip.AddrPortFrom(t.Address, t.Port) || (d != v65Upload && d != v65Download) {
		return v65TransferSample{}, errV65IPerfPolicy
	}
	start, err := a.Meter()
	if err != nil {
		return v65TransferSample{}, errV65SiteMeter
	}
	guard := newV65TrafficGate(start, p.MaxWireBytes, p.StopReserve)
	if !guard.Valid {
		return v65TransferSample{}, errV65SiteCap
	}
	run, cancel := context.WithTimeout(ctx, l.Timeout)
	defer cancel()
	stop := make(chan struct{})
	watched := make(chan error, 1)
	go func() {
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				watched <- nil
				return
			case <-run.Done():
				watched <- run.Err()
				return
			case <-ticker.C:
				v, e := a.Meter()
				_, _, halt := guard.observe(v)
				if e != nil || !guard.Valid {
					cancel()
					watched <- errV65SiteMeter
					return
				}
				if halt {
					cancel()
					watched <- errV65SiteCap
					return
				}
			}
		}
	}()
	var sample v65TransferSample
	sample, err = a.runPair(run, t, p, d, l, start)
	close(stop)
	watchErr := <-watched
	v, meterErr := a.Meter()
	wire, _, halt := guard.observe(v)
	if meterErr != nil || !guard.Valid || errors.Is(watchErr, errV65SiteMeter) {
		return v65TransferSample{}, errV65SiteMeter
	}
	if halt || errors.Is(watchErr, errV65SiteCap) {
		return v65TransferSample{}, errV65SiteCap
	}
	if err != nil {
		return v65TransferSample{}, err
	}
	if run.Err() != nil {
		return v65TransferSample{}, run.Err()
	}
	sample.IPerf.WireBytes = wire
	return sample, nil
}

func (a *v65IPerfAdapter) runPair(ctx context.Context, t v65Target, p v65IPerfSite, d v65Direction, l v65TransferLimits, start v65Meter) (v65TransferSample, error) {
	primary := t.Port
	retried := false
	fmtU := func(v uint64) string { return strconv.FormatUint(v, 10) }
	measure := func(request uint64, check v65TransferLimits, warmup bool) (v65TransferSample, uint64, *float64, error) {
		raw, e := v65PhaseCall(ctx, &retried, start, p, l.MaxPayload, a.Meter, 3*time.Second, func() ([]byte, error) {
			if retried && t.BackupPort != 0 {
				t.Port = t.BackupPort

			}
			args := []string{"-4", "-c", t.Address.String(), "-p", fmtU(uint64(t.Port)), "-J", "-P", "1", "-n", fmtU(request), "-l", fmtU(v65IPerfBlock), "-b", fmtU(p.PacingBPS), "--connect-timeout", "2000", "-i", "0.25"}
			if d == v65Download {
				args = append(args, "-R")
			}
			data, err := a.Tool.invoke(ctx, 1<<20, args...)
			if err == nil {
				err = v65IPerfReportedError(data)
			}
			return data, err
		})
		if e != nil {
			return v65TransferSample{}, 0, nil, e
		}
		sample, e := v65DecodeIPerfPhase(raw, t, d, check, warmup)
		if e != nil {
			return v65TransferSample{}, 0, nil, e
		}
		var j struct {
			Start struct {
				Version   string
				TestStart struct {
					Bytes   uint64
					Bidir   int
					Blksize uint64
					Rate    uint64 `json:"target_bitrate"`
				} `json:"test_start"`
			}
			End struct {
				Sent    struct{ Bytes uint64 } `json:"sum_sent"`
				Streams []struct {
					Sender struct {
						MeanRTT *float64 `json:"mean_rtt"`
					}
				}
			}
		}
		if json.Unmarshal(raw, &j) != nil || j.Start.Version != "iperf "+a.Tool.version ||
			j.Start.TestStart.Bytes != request || j.Start.TestStart.Bidir != 0 || j.Start.TestStart.Blksize != v65IPerfBlock ||
			j.Start.TestStart.Rate != p.PacingBPS || j.End.Sent.Bytes == 0 || j.End.Sent.Bytes > check.MaxPayload ||
			len(j.End.Streams) != 1 {
			return v65TransferSample{}, 0, nil, errV65IPerfMetadata
		}
		var rtt *float64
		if us := j.End.Streams[0].Sender.MeanRTT; us != nil && *us > 0 && *us <= 60_000_000 {
			ms := *us / 1000
			rtt = &ms
		}
		return sample, j.End.Sent.Bytes, rtt, nil
	}
	// A warm-up phase is a separate finite invocation. Its larger actual
	// sender/receiver total, not the requested -n, reduces the sample budget.
	warmLimit := l
	warmLimit.MaxPayload = l.MaxPayload - p.SampleRequest - v65IPerfBlock
	warm, sentWarm, _, e := measure(p.WarmupRequest, warmLimit, true)
	if e != nil {
		return v65TransferSample{}, errors.Join(errV65Warmup, e)
	}
	remaining := l.MaxPayload - max(warm.ReceivedBytes, sentWarm)
	if remaining < p.SampleRequest+v65IPerfBlock {
		return v65TransferSample{}, errV65SiteCap
	}
	l.MaxPayload = remaining
	sample, sent, rtt, e := measure(p.SampleRequest, l, false)
	if e != nil {
		return v65TransferSample{}, errors.Join(errV65Sample, e)
	}
	sample.IPerf = &v65IPerfEvidence{
		BackupPortUsed: t.Port != primary, ToolVersion: a.Tool.version, PacingBPS: p.PacingBPS, WarmupRequested: p.WarmupRequest,
		WarmupReceived: warm.ReceivedBytes, WarmupSent: sentWarm, WarmupDuration: warm.Duration,
		SampleRequested: p.SampleRequest, SampleSent: sent, LoadedSenderMeanRTTMilliseconds: rtt,
		IdleRTTUnavailable: "no-separately-approved-idle-latency-target",
	}
	if rtt == nil {
		sample.IPerf.LoadedRTTUnavailable = "sender-did-not-report-rtt"
	}
	return sample, nil
}

// Allow one short handshake retry across BOTH phases of a direction. The
// original timeout, traffic watchdogs and site reservation stay in force.
func v65PhaseCall(ctx context.Context, retried *bool, start v65Meter, p v65IPerfSite, required uint64, meter func() (v65Meter, error), delay time.Duration, call func() ([]byte, error)) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	before, err := meter()
	if err != nil {
		return nil, errV65SiteMeter
	}
	gate := newV65TrafficGate(start, p.MaxWireBytes, p.StopReserve)
	if _, _, stop := gate.observe(before); !gate.Valid {
		return nil, errV65SiteMeter
	} else if stop {
		return nil, errV65SiteCap
	}
	data, err := call()
	if *retried || (!errors.Is(err, errV65IPerfBusy) && !errors.Is(err, errV65IPerfReset)) {
		return data, err
	}
	after, e := meter()
	_, _, stop := gate.observe(after)
	if e != nil || !gate.Valid {
		return nil, errV65SiteMeter
	}
	if stop {
		return nil, errV65SiteCap
	}
	// A partial transfer must not be replayed. Count unrelated traffic too.
	if after.RX-before.RX+after.TX-before.TX > 8192 {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= delay {
		return nil, err
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
	}
	now, e := meter()
	used, _, stop := gate.observe(now)
	if e != nil || !gate.Valid {
		return nil, errV65SiteMeter
	}
	if stop || required > gate.Limit-gate.Reserved-used {
		return nil, errV65SiteCap
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	*retried = true
	return call()
}
