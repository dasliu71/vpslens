package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestSecondReviewIncompleteMeasurements(t *testing.T) {
	for _, state := range []string{"cancelled", "timeout", "interrupted", "transport-interrupted"} {
		for _, count := range []int{0, 1, 3, 4, 5} {
			t.Run(fmt.Sprintf("%s/%d", state, count), func(t *testing.T) {
				m := HealthMeasurement{ID: "fixture", Status: "success"}
				for i := 0; i < count; i++ {
					a := HealthSample{MS: number(float64(i + 1))}
					if i >= 3 {
						a = HealthSample{Failure: "timeout"}
					}
					m.Attempts = append(m.Attempts, a)
				}
				r := HealthRun{State: state, Configured: 1, Results: []HealthMeasurement{m}}
				normalizeHealthRead(&r)
				got := r.Results[0]
				if got.ValidSamples != min(count, 3) || got.Finished != (count == 5) || len(got.Attempts) != count {
					t.Fatal(got)
				}
				if count < 5 && (got.Status != state || r.Stats.Done != 0 || r.Stats.Unexecuted != 1) {
					t.Fatal(got, r.Stats)
				}
				if count == 5 && (got.Status != "success" || r.Stats.Done != 1 || r.Stats.Failed != 0) {
					t.Fatal(got, r.Stats)
				}
				if count >= 3 && (got.Median == nil || *got.Median != 2) {
					t.Fatal(got)
				}
			})
		}
	}
}
func TestSecondReviewHistoryUsesObservationVerdict(t *testing.T) {
	ctx := context.Background()
	s := newServer(testDB(t), Config{Name: "hub", Options: Options{Returns: map[string]string{"fixture": "59.43.1.1"}}})
	s.admin = "fixture"
	now := time.Now().Unix()
	rows := s.healthPaths(ctx, "reference", "IPv4", nil)
	if len(rows) != 1 || rows[0].Trace != nil || rows[0].Status != "unavailable" {
		t.Fatal(rows)
	}
	add := func(at int64, reached bool) {
		tr := Trace{At: at, Label: "fixture", Family: "IPv4", Reached: reached, RouteKey: routeFingerprint(s.admin, s.cfg.Returns["fixture"])}
		body, _ := json.Marshal(tr)
		if _, e := s.db.Exec("INSERT INTO traces VALUES(?,?,?,?,?)", "hub", "fixture", at, "fixture", body); e != nil {
			t.Fatal(e)
		}
	}
	add(now-901, true)
	rows = s.healthPaths(ctx, "reference", "IPv4", nil)
	if rows[0].Trace != nil || rows[0].Status != "unavailable" {
		t.Fatal(rows)
	}
	for i, reached := range []bool{false, true} {
		at := now - 3 + int64(i)
		add(at, reached)
		rows = s.healthPaths(ctx, "reference", "IPv4", nil)
		run := HealthRun{State: "running", Paths: rows, PlannedPaths: 1}
		settleHealthRun(&run)
		if rows[0].Source != "history" || rows[0].Trace == nil || rows[0].Trace.At != at || rows[0].Trace.RouteKey != "" || run.Stats.Configured != 1 {
			t.Fatal(rows, run)
		}
		if !reached && (rows[0].Status != "unconfirmed" || run.State != "partial" || run.Stats.Failed != 0 || run.Stats.Unconfirmed != 1) {
			t.Fatal(rows, run)
		}
		if reached && (rows[0].Status != "reached" || run.State != "complete" || run.Stats.Failed != 0) {
			t.Fatal(rows, run)
		}
	}
	run := HealthRun{State: "running", Paths: rows, PlannedPaths: 1, PlannedExternal: 2, External: []HealthExternalResult{{Kind: "bandwidth", Status: "budget"}}}
	settleHealthRun(&run)
	if run.State != "partial" || run.Stats.Configured != 3 || run.Stats.Done != 2 || run.Stats.Budget != 1 || run.Stats.Unexecuted != 1 {
		t.Fatal(run)
	}
}
func TestSecondReviewPersistedHandoffDoesNotChange(t *testing.T) {
	for _, link := range []struct{ family, addr, prefix, narrow string }{
		{"IPv4", "59.43.1.25", "59.43.1.0/24", "59.43.1.0/32"},
		{"IPv6", "240e:12:3456::25", "240e:12:3456::/48", "240e:12:3456::/64"},
	} {
		t.Run(link.family, func(t *testing.T) {
			now := time.Now().Unix()
			first := EntranceRecord{Prefix: netip.MustParsePrefix(link.prefix), Network: 4809, Location: "first", Source: "fixture", Revision: "1"}
			second := first
			second.Location, second.Revision = "second", "2"
			narrow := second
			narrow.Prefix = netip.MustParsePrefix(link.narrow)
			db := testDB(t)
			s := newServer(db, Config{Name: "hub", Agents: map[string]string{"agent": strings.Repeat("x", 40)}, EntranceRecords: []EntranceRecord{first}})
			trace := Trace{At: now, Family: link.family, Label: "fixture", Hops: []Hop{{TTL: 1, Address: link.addr, AS: 4809}}}
			if e := s.saveTrace("agent", trace); e != nil {
				t.Fatal(e)
			}
			original, err := db.Query("SELECT payload FROM traces")
			if err != nil {
				t.Fatal(err)
			}
			original.Next()
			var before []byte
			if err = original.Scan(&before); err != nil {
				t.Fatal(err)
			}
			original.Close()
			for _, c := range []struct {
				catalog  []EntranceRecord
				entrance string
				conflict bool
				differs  bool
			}{
				{[]EntranceRecord{first}, "first", false, false},
				{[]EntranceRecord{second}, "second", false, true},
				{nil, "", false, true},
				{[]EntranceRecord{narrow}, "", false, true},
				{[]EntranceRecord{first, second}, "", true, true},
			} {
				s2 := newServer(db, Config{Name: "hub", Agents: s.cfg.Agents, EntranceRecords: c.catalog})
				w := httptest.NewRecorder()
				s2.routeAPI(w, httptest.NewRequest("GET", "/api/routes?node=agent", nil))
				var out []Trace
				if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out) != 1 {
					t.Fatal(w.Code, w.Body.String())
				}
				got := out[0]
				if got.At != now || got.Details.Entrance != "first" || got.Details.Revision != "1" || got.Hops[0].Address != link.prefix {
					t.Fatal(got)
				}
				if c.differs {
					x := got.Reinterpretation
					if x == nil || x.InterpretedAt < now || x.Details.Entrance != c.entrance || x.Details.Conflict != c.conflict {
						t.Fatal(x)
					}
				} else if got.Reinterpretation != nil {
					t.Fatal(got.Reinterpretation)
				}
			}
			var legacy Trace
			if json.Unmarshal(before, &legacy) != nil {
				t.Fatal("snapshot")
			}
			legacy.EvidenceSnapshot = 0
			legacy.interpretStoredRoute([]EntranceRecord{second}, now+1)
			if legacy.Details.Entrance != "" || legacy.LegacyEvidence == nil || legacy.LegacyEvidence.Revision != "1" || legacy.Reinterpretation.Details.Revision != "2" {
				t.Fatal(legacy)
			}
			var after []byte
			if db.QueryRow("SELECT payload FROM traces").Scan(&after) != nil || string(before) != string(after) {
				t.Fatal("read altered the observation")
			}
		})
	}
}
