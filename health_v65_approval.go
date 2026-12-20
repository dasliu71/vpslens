package main

import (
	"errors"
	"io"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
)

const v65ApprovalLimit = 64 << 10

// Local-only admission document. Its references identify evidence an
// operator has already inspected; a URL or a discoverable port alone never
// proves authorization. No fields are populated from the panel.
type v65Approval struct {
	Schema                                          int
	ManualDailyLimit                                uint64 `json:",omitempty"`
	PriorityProvince, EgressInterface               string
	VerifiedOn, Expires                             time.Time
	NetworkApproved, EgressCounterVerified          bool
	DomesticOptional                                bool
	QuotaRemaining, BidirectionalLimit, StopReserve uint64
	Measurements                                    []v65ApprovalTarget
	PacketEcho                                      v65ApprovalTarget
}

type v65ApprovalTarget struct {
	ID, Kind, Province, Carrier string
	Address                     netip.Addr
	Port, UDPPort, BackupPort   uint16
	Protocols                   []string
	OperatorURL, PermissionURL  string
	VerifiedOn                  time.Time
}

var errV65Approval = errors.New("measurement approvals or egress attestation missing, expired, or invalid")

func v65ReadLocalApproval(input io.Reader, now time.Time) (v65Approval, error) {
	var a v65Approval
	if input == nil {
		return a, errV65Approval
	}
	limited := &io.LimitedReader{R: input, N: v65ApprovalLimit + 1}
	if decode(limited, &a) != nil || limited.N <= 0 || !a.valid(now) {
		return v65Approval{}, errV65Approval
	}
	return a, nil
}

func (a v65Approval) valid(now time.Time) bool {
	manual := a.Schema == 2
	switch a.Schema {
	case 1:
		if a.ManualDailyLimit != 0 || !v65FreshReceipt(a.VerifiedOn, now, 2*time.Hour) || !a.Expires.After(now) || a.Expires.After(a.VerifiedOn.Add(2*time.Hour)) {
			return false
		}
	case 2:
		if a.VerifiedOn.IsZero() || a.VerifiedOn.After(now) || (!a.Expires.IsZero() && !a.Expires.After(now)) || a.ManualDailyLimit < a.BidirectionalLimit || a.ManualDailyLimit > v65TrialMax || a.QuotaRemaining < a.ManualDailyLimit {
			return false
		}
	default:
		return false
	}
	if !a.NetworkApproved || !a.EgressCounterVerified ||
		strings.TrimSpace(a.EgressInterface) != a.EgressInterface || !label.MatchString(a.EgressInterface) ||
		a.EgressInterface == "lo" || len(a.EgressInterface) > 15 ||

		a.BidirectionalLimit > v65TrialMax || a.BidirectionalLimit <= a.StopReserve ||
		a.StopReserve < v65MinGlobalReserve || a.QuotaRemaining < a.BidirectionalLimit ||
		len(a.Measurements) < 38 || len(a.Measurements) > 60 || !a.PacketEcho.validMode(now, manual) ||
		(a.PacketEcho.Kind != "udp-echo" && a.PacketEcho.Kind != "udp-pmtu") {
		return false
	}
	plan := a.plan()
	if len(plan.readiness(a.PriorityProvince)) != 0 {
		return false
	}
	for _, t := range a.Measurements {
		if !t.validMode(now, manual) || t.ID == a.PacketEcho.ID {
			return false
		}
	}
	return true
}

func (a v65Approval) plan() v65Plan {
	p := v65Plan{QuotaRemaining: a.QuotaRemaining, Budget: a.BidirectionalLimit, CounterVerified: a.EgressCounterVerified, DomesticOptional: a.DomesticOptional}
	for _, entry := range a.Measurements {
		p.Targets = append(p.Targets, entry.target())
	}
	return p
}

func (t v65ApprovalTarget) target() v65Target {
	return v65Target{ID: t.ID, Kind: t.Kind, Province: t.Province, Carrier: t.Carrier, Address: t.Address, Port: t.Port, UDPPort: t.UDPPort, BackupPort: t.BackupPort,
		Protocols: slices.Clone(t.Protocols), OperatorEvidence: t.OperatorURL, PermissionEvidence: t.PermissionURL, CheckedAt: t.VerifiedOn}
}

func (t v65ApprovalTarget) valid(now time.Time) bool { return t.validMode(now, false) }
func (t v65ApprovalTarget) validMode(now time.Time, manual bool) bool {
	if t.BackupPort != 0 && ((t.Kind != "international" && t.Kind != "domestic") || t.BackupPort == t.Port || t.BackupPort < 1024) {
		return false
	}
	if !label.MatchString(t.ID) || !t.Address.Is4() || !publicIP(t.Address) || t.Port == 0 || (t.Kind != "route" && t.UDPPort != 0) ||
		!v65EvidenceReference(t.OperatorURL) || !v65EvidenceReference(t.PermissionURL) ||
		t.VerifiedOn.IsZero() || t.VerifiedOn.After(now) || (!manual && !v65FreshReceipt(t.VerifiedOn, now, 30*24*time.Hour)) {
		return false
	}
	var required []string
	switch t.Kind {
	case "latency":
		required = []string{"tcp-connect"}
	case "route":
		required = []string{"tcp", "udp"}
	case "domestic", "international":
		required = []string{"download", "iperf3", "upload"}
	case "udp-echo":
		required = []string{"udp-echo-1400"}
	case "udp-pmtu":
		required = []string{"udp-pmtu-1400"}
	default:
		return false
	}
	controls := slices.Clone(t.Protocols)
	slices.Sort(controls)
	return slices.Equal(controls, required)
}

func v65FreshReceipt(stamp, now time.Time, maxAge time.Duration) bool {
	return !stamp.IsZero() && !stamp.After(now) && now.Sub(stamp) <= maxAge
}

func v65EvidenceReference(s string) bool {
	if len(s) > 512 {
		return false
	}
	u, e := url.Parse(s)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" &&
		u.Fragment == "" && strings.Contains(u.Hostname(), ".")
}
