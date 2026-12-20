package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/netip"
	"sort"
	"time"
)

const traceRevision = "route-evidence-1"

type HealthPath struct {
	CacheError                     bool `json:",omitempty"`
	ID, Mode, Source, Status, Tier string
	Trace                          *Trace
	Observations                   []Trace `json:",omitempty"`
}

func routeFingerprint(secret, dst string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte("vpslens/route/" + traceRevision + "/" + dst))
	return hex.EncodeToString(m.Sum(nil))
}
func healthPathVerdict(t *Trace) string {
	if t == nil {
		return "unavailable"
	}
	if t.Reached {
		return "reached"
	}
	if t.Error != "" {
		return "unavailable"
	}
	if len(t.Attempts) > 0 {
		for _, a := range t.Attempts {
			if a.Status == "unconfirmed" {
				return "unconfirmed"
			}
		}
		return "unavailable"
	}
	return "unconfirmed"
}
func (s *server) healthPathIDs(mode, family string, selected []string) []string {
	if mode == "skip" {
		return nil
	}
	var ids []string
	for key, address := range s.cfg.Returns {
		if a, e := netip.ParseAddr(address); e == nil && (family == "IPv4") == a.Is4() {
			ids = append(ids, key)
		}
	}
	sort.Strings(ids)
	if mode == "deep" {
		return selected
	}
	return ids
}
func (s *server) healthPaths(ctx context.Context, mode, family string, selected []string) []HealthPath {
	ids := s.healthPathIDs(mode, family, selected)
	batch := randomID()
	var out []HealthPath
	remaining := 6
	for _, id := range ids {
		address := s.cfg.Returns[id]
		row := HealthPath{ID: id, Mode: mode, Status: "unavailable"}
		if ctx.Err() != nil {
			row.Status = "not-run"
		} else if mode == "reference" {
			r := s.db.QueryRow("SELECT payload FROM traces WHERE node=? AND label=? AND stamp>=? ORDER BY stamp DESC LIMIT 1", s.cfg.Name, id, time.Now().Unix()-900)
			var b []byte
			var t Trace
			if r.Scan(&b) == nil && json.Unmarshal(b, &t) == nil && t.Family == family && t.method() == "UDP" &&
				t.RouteKey != "" && hmac.Equal([]byte(t.RouteKey), []byte(routeFingerprint(s.admin, address))) {
				if t.Quality == nil {
					t.Quality = qualityLabel(t.Hops)
				}
				row.Source = "history"
				row.Status = healthPathVerdict(&t)
				t.RouteKey = ""
				t.interpretStoredRoute(s.cfg.EntranceRecords, time.Now().Unix())
				row.Trace = &t
			}
		} else if remaining > 0 {
			row.Source = "live"
			var tries []routeObservation
			attempts := 1
			if mode == "deep" {
				attempts = 3
			}
			for i := 0; i < attempts && remaining > 0 && ctx.Err() == nil; i++ {
				remaining--
				t := diagnose(ctx, id, netip.MustParseAddr(address))
				t.identify()
				if ctx.Err() == nil && t.Error == "" && t.Visible > 0 && s.db != nil {
					s.mu.Lock()
					err := s.saveTrace(s.cfg.Name, t)
					s.mu.Unlock()
					if err != nil {
						row.CacheError = true
					}
				}
				t.Quality = qualityLabel(t.Hops)
				e := routeEvidence(t, s.cfg.EntranceRecords)
				t.Details = &e
				t.EvidenceSnapshot = routeEvidenceSnapshot
				t.mask()
				tries = append(tries, routeObservation{Trace: t, Evidence: e, Run: randomID(), Target: address, Method: t.method(), Family: t.Family, Batch: batch, Direct: true})
				if i+1 < attempts && !waitHealth(ctx, time.Second) {
					break
				}
			}
			if len(tries) > 0 {
				t := tries[0].Trace
				row.Trace = &t
				row.Status = healthPathVerdict(&t)
				row.Tier = routeTier(tries)
				for _, v := range tries {
					row.Observations = append(row.Observations, v.Trace)
					if v.Trace.Reached {
						row.Status = "reached"
					} else if row.Status == "unavailable" && healthPathVerdict(&v.Trace) == "unconfirmed" {
						row.Status = "unconfirmed"
					}
				}
			}
		} else {
			row.Status = "not-run"
		}
		out = append(out, row)
	}
	applyQualityBatch(out)
	return out
}
