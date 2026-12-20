package main

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"
)

const v65LatencyAttempts = 20

type v65LatencyResult struct {
	ID, Province, Carrier    string
	Protocol, Family, Status string
	Attempts                 []HealthSample
	Stats                    v65LatencyStats
}

func v65LatencyTargets(priority string, inventory []v65Target) ([]v65Target, error) {
	regions := v65RegionsFor(priority, 6)
	if regions == nil {
		return nil, errors.New("invalid priority province")
	}
	valid := map[string]v65Target{}
	addr, id := map[netip.Addr]string{}, map[string]bool{}
	for _, t := range inventory {
		if t.Kind != "latency" || !slices.Contains(regions, t.Province) || !slices.Contains(healthCarriers, t.Carrier) {
			continue
		}
		slot := t.Province + "/" + t.Carrier
		if _, exists := valid[slot]; exists {
			return nil, errors.New("one active latency target required per slot")
		}
		if strings.TrimSpace(t.ID) == "" || id[t.ID] || addr[t.Address] != "" || !t.Address.Is4() || !publicIP(t.Address) || t.Port == 0 ||
			strings.TrimSpace(t.OperatorEvidence) == "" || strings.TrimSpace(t.PermissionEvidence) == "" ||
			t.CheckedAt.IsZero() || !slices.Contains(t.Protocols, "tcp-connect") {
			return nil, errors.New("latency inventory contains an unapproved or duplicate target")
		}
		valid[slot] = t
		id[t.ID], addr[t.Address] = true, slot
	}
	out := make([]v65Target, 0, 18)
	for _, p := range regions {
		for _, carrier := range healthCarriers {
			t, ok := valid[p+"/"+carrier]
			if !ok {
				return nil, errors.New("latency inventory lacks an approved slot")
			}
			out = append(out, t)
		}
	}
	return out, nil
}

// A diagnostic run is independent of the five-sample legacy Agent protocol.
// Report partial raw samples without filling in unexecuted requests.
func v65MeasureLatency(ctx context.Context, priority string, inventory []v65Target, dial tcpDial, onResult func(v65LatencyResult)) ([]v65LatencyResult, error) {
	return v65MeasureLatencyWithSpacing(ctx, priority, inventory, dial, onResult, 75*time.Millisecond)
}

func v65MeasureLatencyWithSpacing(ctx context.Context, priority string, inventory []v65Target, dial tcpDial, onResult func(v65LatencyResult), spacing time.Duration) ([]v65LatencyResult, error) {
	targets, err := v65LatencyTargets(priority, inventory)
	if err != nil {
		return nil, err
	}
	if dial == nil {
		d := &net.Dialer{}
		dial = d.DialContext
	}
	out := make([]v65LatencyResult, 0, len(targets))
	for _, t := range targets {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		row := v65LatencyResult{ID: t.ID, Province: t.Province, Carrier: t.Carrier, Protocol: "tcp-connect", Family: "IPv4", Status: "failed"}
		for i := 0; i < v65LatencyAttempts && ctx.Err() == nil; i++ {
			s := measureHealthTCP(ctx, netip.AddrPortFrom(t.Address, t.Port), dial)
			row.Attempts = append(row.Attempts, s)
			if spacing > 0 && i+1 < v65LatencyAttempts && ctx.Err() == nil {
				timer := time.NewTimer(spacing)
				select {
				case <-ctx.Done():
				case <-timer.C:
				}
				timer.Stop()
			}
		}
		row.Stats = v65Summarize(row.Attempts)
		if ctx.Err() != nil {
			row.Status = "cancelled"
		} else if row.Stats.Comparable {
			row.Status = "complete"
		} else if row.Stats.Valid > 0 {
			row.Status = "insufficient"
		}
		out = append(out, row)
		if onResult != nil {
			onResult(row)
		}
	}
	return out, ctx.Err()
}
