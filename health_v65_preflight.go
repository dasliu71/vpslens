package main

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"
)

const v65TrialMax uint64 = 10_000_000_000
const v65TrialWarn uint64 = 8_000_000_000

func v65RegionsFor(priority string, n int) []string {
	province := strings.ToUpper(strings.TrimSpace(priority))
	if !slices.Contains(healthRegions, province) || (n != 4 && n != 6) {
		return nil
	}
	out := []string{province}
	for _, p := range []string{"BJ", "SH", "GD", "ZJ", "SC", "JS"} {
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
		if len(out) == n {
			return out
		}
	}
	return nil
}

// A test plan is local operator input, not a list supplied by the browser.
// A prepared inventory is not evidence that a target answered.
type v65Target struct {
	ID, Kind, Province, Carrier          string
	Address                              netip.Addr
	Port, UDPPort, BackupPort            uint16
	Protocols                            []string
	OperatorEvidence, PermissionEvidence string
	CheckedAt                            time.Time
}
type v65Plan struct {
	Targets                []v65Target
	QuotaRemaining, Budget uint64
	CounterVerified        bool
	DomesticOptional       bool
}

func (t v65Target) bandwidthApproved() bool {
	return (t.Kind == "domestic" && slices.Contains(healthCarriers, t.Carrier) || t.Kind == "international") &&
		strings.TrimSpace(t.ID) != "" && t.Address.Is4() && publicIP(t.Address) && t.Port != 0 &&
		strings.TrimSpace(t.OperatorEvidence) != "" && strings.TrimSpace(t.PermissionEvidence) != "" &&
		!t.CheckedAt.IsZero() && slices.Contains(t.Protocols, "upload") && slices.Contains(t.Protocols, "download")
}

func (p v65Plan) readiness(priority string) []string {
	latency, selectedRoutes := v65RegionsFor(priority, 6), v65RegionsFor(priority, 4)
	if latency == nil || selectedRoutes == nil {
		return []string{"priority province is invalid"}
	}
	var gaps []string
	if !p.CounterVerified || p.Budget == 0 || p.Budget > v65TrialMax || p.QuotaRemaining < p.Budget {
		gaps = append(gaps, "traffic meter, quota or budget not verified")
	}
	slots := map[string]bool{}
	seenID, seenAddr := map[string]bool{}, map[string]bool{}
	domestic := map[string]int{}
	offshore := 0
	for _, t := range p.Targets {
		// A private inventory can contain approved entries for multiple
		// possible priority regions; extras are never dialed by this plan.
		if slices.Contains(healthRegions, t.Province) &&
			(t.Kind == "latency" && !slices.Contains(latency, t.Province) ||
				t.Kind == "route" && !slices.Contains(selectedRoutes, t.Province)) {
			continue
		}
		id := strings.TrimSpace(t.ID)
		addr := t.Kind + "/" + t.Address.String()
		if id == "" || !t.Address.Is4() || !publicIP(t.Address) || t.Port == 0 || t.Kind != "route" && t.UDPPort != 0 || seenID[id] || seenAddr[addr] ||
			strings.TrimSpace(t.PermissionEvidence) == "" || strings.TrimSpace(t.OperatorEvidence) == "" || t.CheckedAt.IsZero() {
			gaps = append(gaps, "unverified or duplicate target: "+id)
			continue
		}
		seenID[id], seenAddr[addr] = true, true
		switch t.Kind {
		case "latency":
			if !slices.Contains(latency, t.Province) || !slices.Contains(healthCarriers, t.Carrier) || !slices.Contains(t.Protocols, "tcp-connect") {
				gaps = append(gaps, "invalid latency slot: "+id)
				continue
			}
			slots[t.Kind+"/"+t.Province+"/"+t.Carrier] = true
		case "route":
			if !slices.Contains(selectedRoutes, t.Province) || !slices.Contains(healthCarriers, t.Carrier) || !slices.Contains(t.Protocols, "tcp") || !slices.Contains(t.Protocols, "udp") {
				gaps = append(gaps, "invalid route slot: "+id)
				continue
			}
			slots[t.Kind+"/"+t.Province+"/"+t.Carrier] = true
		case "domestic", "international":
			if !slices.Contains(t.Protocols, "upload") || !slices.Contains(t.Protocols, "download") {
				gaps = append(gaps, "missing bidirectional permission: "+id)
				continue
			}
			if t.Kind == "domestic" {
				if !slices.Contains(healthCarriers, t.Carrier) {
					gaps = append(gaps, "unverified domestic operator: "+id)
					continue
				}
				domestic[t.Carrier]++
			} else {
				offshore++
			}
		default:
			gaps = append(gaps, "unknown target kind: "+id)
		}
	}
	for _, carrier := range healthCarriers {
		for _, p := range latency {
			if !slots["latency/"+p+"/"+carrier] {
				gaps = append(gaps, "missing latency: "+p+"/"+carrier)
			}
		}
		for _, p := range selectedRoutes {
			if !slots["route/"+p+"/"+carrier] {
				gaps = append(gaps, "missing route: "+p+"/"+carrier)
			}
		}
		if n := domestic[carrier]; n < 2 && !p.DomesticOptional {
			gaps = append(gaps, fmt.Sprintf("domestic %s: %d/2 verified", carrier, n))
		}
	}
	if offshore < 8 {
		gaps = append(gaps, fmt.Sprintf("international: %d/8 verified", offshore))
	}
	return gaps
}
