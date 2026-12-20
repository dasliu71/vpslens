package main

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// EntranceRecord describes a verified network handoff, not IP geolocation.
// Keep source and revision attached to each observation after redaction.
type EntranceRecord struct {
	Prefix                     netip.Prefix
	Network                    uint32
	Location, Source, Revision string
}

type RouteEvidence struct {
	Foreign, International, Entrance, Access string
	Source, Revision, LastVisible            string
	MeasuredAt                               int64
	EntranceNetwork                          uint32
	Conflict                                 bool
}

func routeNetwork(as uint32) string {
	switch as {
	case 4134:
		return "163"
	case 4809:
		return "CN2"
	case 23764:
		return "CTGNet"
	case 9929:
		return "AS9929"
	case 10099:
		return "AS10099"
	case 4837:
		return "AS4837"
	case 58453:
		return "CMI"
	case 58807:
		return "CMIN2"
	case 9808:
		return "CMNET"
	}
	return ""
}

// Only independently verified handoff entries can locate an entrance. In their
// absence we report observed clues, not a claimed crossing or inferred city.
func routeEvidence(t Trace, verified []EntranceRecord) RouteEvidence {
	e := RouteEvidence{MeasuredAt: t.At, Conflict: t.Conflict}
	n := len(t.Hops)
	if t.Reached && n > 0 {
		n--
	}
	visible := 0
	handoff := false
	var previous Hop
	for _, h := range t.Hops[:n] {
		observed, err := netip.ParsePrefix(h.Address)
		if err != nil {
			if a, err := netip.ParseAddr(h.Address); err == nil && a.Zone() == "" {
				observed = netip.PrefixFrom(a, a.BitLen())
			}
		}
		a := observed.Addr()
		if !a.IsValid() || !publicIP(a) {
			previous = Hop{}
			continue
		}
		visible++
		k := routeNetwork(h.AS)
		if k != "" {
			e.LastVisible = k
		}
		if k == "" && e.Foreign == "" && !handoff && h.AS != 0 {
			if carrier, ok := carriers[h.AS]; ok {
				e.Foreign = carrier
			}
		}
		if !handoff {
			for _, r := range verified {
				if !r.Prefix.IsValid() || r.Prefix.Bits() > observed.Bits() || !r.Prefix.Contains(a) || r.Source == "" || r.Revision == "" || r.Location == "" || r.Network == 0 {
					continue
				}
				if h.AS != r.Network {
					e.Conflict = true
					continue
				}
				if !handoff {
					e.Entrance, e.Source, e.Revision = r.Location, r.Source, r.Revision
					e.EntranceNetwork = h.AS
					if previous.TTL+1 == h.TTL {
						e.International = routeNetwork(previous.AS)
					}
					handoff = true
				} else if r.Location != e.Entrance || r.Source != e.Source || r.Revision != e.Revision {
					e.Conflict = true
				}
			}
		}
		previous = h
	}
	if e.Conflict {
		e.Entrance, e.International = "", ""
		e.EntranceNetwork = 0
	}
	if !handoff && visible > 0 && !e.Conflict && t.CN2Prefixes >= 2 {
		e.International = "CN2 clues"
	}
	// A silent destination does not establish the customer access network.
	if t.Reached && n > 0 && len(t.Hops) > n {
		e.Access = routeNetwork(t.Hops[n].AS)
	}
	return e
}

type routeObservation struct {
	Trace    Trace
	Evidence RouteEvidence
	// A separate run ID and time, and a pinned target/family/method are all
	// required. Imported history, reused reports and cached paths never count.
	Run, Target, Method, Family, Batch string
	Direct                             bool
}

func routeTier(in []routeObservation) string {
	if len(in) < 3 {
		return ""
	}
	ref := in[0]
	if ref.Target == "" || ref.Batch == "" || (ref.Family != "IPv4" && ref.Family != "IPv6") || (ref.Method != "UDP" && ref.Method != "ICMP") {
		return ""
	}
	votes := map[string]bool{}
	stamps := map[int64]bool{}
	result := ""
	for _, v := range in {
		e := v.Evidence
		if !v.Direct || v.Run == "" || v.Target != ref.Target || v.Batch != ref.Batch || v.Method != ref.Method || v.Family != ref.Family ||
			!v.Trace.Reached || v.Trace.Conflict || v.Trace.Error != "" || e.Conflict ||
			v.Trace.At <= 0 || e.MeasuredAt != v.Trace.At || e.Entrance == "" || e.Source == "" || e.Revision == "" ||
			e.Entrance != ref.Evidence.Entrance || e.Source != ref.Evidence.Source || e.Revision != ref.Evidence.Revision ||
			e.EntranceNetwork != 4809 {
			return ""
		}
		tier := ""
		switch e.International {
		case "CN2":
			tier = "suspected-cn2-gia"
		case "163":
			tier = "suspected-cn2-gt"
		}
		if tier == "" || result != "" && result != tier {
			return ""
		}
		result = tier
		if votes[v.Run] || stamps[v.Trace.At] {
			continue
		}
		votes[v.Run], stamps[v.Trace.At] = true, true
	}
	if len(votes) < 3 {
		return ""
	}
	return result
}

// Target entries require locally approved public literals, with no DNS or
// remote URLs supplied by the UI. Empty nationwide slots remain unconfigured.
var healthRegions = strings.Fields("BJ TJ HE SX NM LN JL HL SH JS ZJ AH FJ JX SD HA HB HN GD GX HI CQ SC GZ YN XZ SN GS QH NX XJ")
var healthCarriers = []string{"telecom", "unicom", "mobile"}

type HealthTarget struct {
	ID, Alias, Address, Province, Carrier, Protocol, Family, Source string
	Port                                                            int
	VerifiedAt                                                      string
}
type HealthCatalog struct {
	Version string
	Targets []HealthTarget
}

func (c HealthCatalog) validate() error {
	if !label.MatchString(c.Version) || len(c.Targets) > 372 {
		return fmt.Errorf("invalid catalog version or size")
	}
	seen := map[string]bool{}
	slots := map[string]bool{}
	for _, t := range c.Targets {
		if !label.MatchString(t.ID) || !label.MatchString(t.Alias) || seen[t.ID] || len(t.Source) < 1 || len(t.Source) > 160 ||
			strings.ContainsAny(t.Source, "\r\n\x00") {
			return fmt.Errorf("invalid target metadata")
		}
		seen[t.ID] = true
		a, e := netip.ParseAddr(t.Address)
		if e != nil || a.Zone() != "" || a.Is4In6() || !publicIP(a) ||
			a.Is4() && t.Family != "IPv4" || a.Is6() && t.Family != "IPv6" {
			return fmt.Errorf("invalid target address or family")
		}
		if (t.Protocol != "tcp" || t.Port < 1 || t.Port > 65535) && (t.Protocol != "icmp" || t.Port != 0) {
			return fmt.Errorf("invalid target protocol or port")
		}
		if _, e := time.Parse(time.RFC3339, t.VerifiedAt); e != nil {
			return fmt.Errorf("invalid verification timestamp")
		}
		if t.Province == "" && t.Carrier == "" {
			continue
		}
		if !slices.Contains(healthRegions, t.Province) || !slices.Contains(healthCarriers, t.Carrier) {
			return fmt.Errorf("invalid region/carrier slot")
		}
		k := strings.Join([]string{t.Province, t.Carrier, t.Protocol, t.Family}, "/")
		if slots[k] {
			return fmt.Errorf("duplicate region/carrier slot")
		}
		slots[k] = true
	}
	return nil
}

const routeEvidenceSnapshot = 1

type RouteInterpretation struct {
	InterpretedAt int64
	Details       RouteEvidence
}

type RouteProvenance struct {
	Source, Revision string
}

// Never substitute a current catalog lookup for the stored observation.
// Older reports did not identify which precision rule was used. Expose their
// provenance but not their unchecked entrance or access conclusions.
func (t *Trace) interpretStoredRoute(current []EntranceRecord, now int64) {
	t.mask()
	t.summarize()
	t.LegacyEvidence = nil
	t.Reinterpretation = nil
	observed := t.Details
	if t.EvidenceSnapshot != routeEvidenceSnapshot || observed == nil {
		if observed != nil && (observed.Source != "" || observed.Revision != "") {
			t.LegacyEvidence = &RouteProvenance{observed.Source, observed.Revision}
		}
		safe := routeEvidence(*t, nil)
		t.Details = &safe
	}
	if !t.Reached {
		t.Details.Access = ""
	}
	fresh := routeEvidence(*t, current)
	if fresh != *t.Details {
		t.Reinterpretation = &RouteInterpretation{InterpretedAt: now, Details: fresh}
	}
}
