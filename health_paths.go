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
	ID, Mode, Status, Tier string
	Trace                  *Trace
	Observations           []Trace `json:",omitempty"`
}

func routeFingerprint(secret, dst string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte("vpslens/route/" + traceRevision + "/" + dst))
	return hex.EncodeToString(m.Sum(nil))
}
func (s *server) healthPaths(ctx context.Context, mode, family string, selected []string) []HealthPath {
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
		ids = selected
	}
	batch := randomID()
	var out []HealthPath
	remaining := 6
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		address := s.cfg.Returns[id]
		row := HealthPath{ID: id, Mode: mode, Status: "unavailable"}
		if mode == "reference" {
			r := s.db.QueryRow("SELECT payload FROM traces WHERE node=? AND label=? AND stamp>=? ORDER BY stamp DESC LIMIT 1", s.cfg.Name, id, time.Now().Unix()-900)
			var b []byte
			var t Trace
			if r.Scan(&b) == nil && json.Unmarshal(b, &t) == nil && t.Family == family && t.method() == "UDP" &&
				t.RouteKey != "" && hmac.Equal([]byte(t.RouteKey), []byte(routeFingerprint(s.admin, address))) {
				row.Status = "referenced"
				t.RouteKey = ""
				t.mask()
				row.Trace = &t
			}
		} else if remaining > 0 {
			var tries []routeObservation
			attempts := 1
			if mode == "deep" {
				attempts = 3
			}
			for i := 0; i < attempts && remaining > 0 && ctx.Err() == nil; i++ {
				remaining--
				t := diagnose(ctx, id, netip.MustParseAddr(address))
				t.identify()
				e := routeEvidence(t, s.cfg.EntranceRecords)
				t.Details = &e
				t.mask()
				tries = append(tries, routeObservation{Trace: t, Evidence: e, Run: randomID(), Target: address, Method: t.method(), Family: t.Family, Batch: batch, Direct: true})
				if i+1 < attempts && !waitHealth(ctx, time.Second) {
					break
				}
			}
			if len(tries) > 0 {
				t := tries[0].Trace
				row.Trace = &t
				row.Status = "unconfirmed"
				if t.Reached {
					row.Status = "reached"
				}
				row.Tier = routeTier(tries)
				for _, v := range tries {
					row.Observations = append(row.Observations, v.Trace)
					if v.Trace.Reached {
						row.Status = "reached"
					}
				}
			}
		}
		out = append(out, row)
	}
	return out
}
