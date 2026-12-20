package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

const v65HistoryTables = `CREATE TABLE IF NOT EXISTS health_full_plan_identity (
	run_id TEXT PRIMARY KEY, fingerprint TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS health_full_trial_receipt (
	receipt TEXT PRIMARY KEY, run_id TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS health_full_runs_by_stamp ON health_full_runs(stamp DESC);`

var v65Beijing = time.FixedZone("UTC+8", 8*3600)

type v65HistoryRow struct {
	ID, State      string
	Started, Ended int64
	WireBytes      uint64
}

type v65LatencyChange struct {
	Province, Carrier              string
	MedianMS, P95MS, FailurePoints float64
}

type v65Comparison struct {
	Available bool
	Reason    string
	Previous  *v65HistoryRow     `json:",omitempty"`
	Latency   []v65LatencyChange `json:",omitempty"`
}

// Full-check inputs only. This fingerprint stays private in SQLite, never in
// API responses. It is based on target identity and measurement semantics,
// not on private authorization links, quota snapshots, or secrets.
func v65PlanFingerprint(priority string, targets []v65Target, methodTags []string) string {
	type record struct {
		ID, Kind, Province, Carrier, Address string
		Port                                 uint16
		UDPPort                              uint16 `json:",omitempty"`
		Protocols                            []string
	}
	type content struct {
		Revision, Priority string
		Targets            []record
		MethodTags         []string
	}
	input := content{Revision: "full-report-latency-1", Priority: priority, MethodTags: slices.Clone(methodTags)}
	for _, t := range targets {
		flags := slices.Clone(t.Protocols)
		slices.Sort(flags)
		input.Targets = append(input.Targets, record{t.ID, t.Kind, t.Province, t.Carrier, t.Address.String(), t.Port, t.UDPPort, flags})
	}
	slices.SortFunc(input.Targets, func(a, b record) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	raw, _ := json.Marshal(input)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

var errV65ReceiptUsed = errors.New("live measurement budget receipt has already been used")

func (s v65JobStore) receiptUnused(receipt string) bool {
	var exists int
	e := s.db.QueryRow(`SELECT 1 FROM health_full_trial_receipt WHERE receipt=?`, receipt).Scan(&exists)
	return errors.Is(e, sql.ErrNoRows)
}

func v65ReceiptKey(a v65Approval) string {
	// A different byte cap, route inventory, or app restart does not make
	// an already-attested traffic window reusable.
	value := sha256.Sum256([]byte(a.EgressInterface + "\x00" + a.VerifiedOn.UTC().Format(time.RFC3339Nano)))
	return hex.EncodeToString(value[:])
}

func (s v65JobStore) startWithFingerprint(id, fp string, at time.Time) (bool, error) {
	return s.startWithReceipt(id, fp, "", at)
}

func (s v65JobStore) startWithReceipt(id, fp, receipt string, at time.Time) (bool, error) {
	return s.startWithBatch(id, fp, receipt, "", at)
}
func (s v65JobStore) startWithBatch(id, fp, receipt, batch string, at time.Time) (bool, error) {
	return s.startReserved(id, fp, receipt, batch, at, v65ManualBudget{})
}
func (s v65JobStore) startReserved(id, fp, receipt, batch string, at time.Time, b v65ManualBudget) (bool, error) {
	if batch != "" && (!healthToken.MatchString(batch) || fp == "" || receipt == "") {
		return false, errors.New("invalid measurement batch")
	}

	if !healthToken.MatchString(id) {
		return false, errors.New("invalid check ID")
	}
	if fp != "" {
		if _, e := hex.DecodeString(fp); len(fp) != 64 || e != nil {
			return false, errors.New("invalid private policy fingerprint")
		}
	}
	tx, e := s.db.Begin()
	if e != nil {
		return false, e
	}
	defer tx.Rollback()
	res, e := tx.Exec(`INSERT INTO health_full_runs(id,stamp,updated,state) VALUES(?,?,?,'running') ON CONFLICT DO NOTHING`, id, at.Unix(), at.Unix())
	if e != nil {
		return false, e
	}
	n, e := res.RowsAffected()
	if e != nil || n != 1 {
		return false, e
	}
	if b != (v65ManualBudget{}) {
		if receipt != "" || !b.available(tx, at) {
			return false, errV65Daily
		}
		if _, e = tx.Exec("INSERT INTO health_full_reservations VALUES(?,?)", id, b.Run); e != nil {
			return false, e
		}
	}
	if receipt != "" {
		lock, e := tx.Exec(`INSERT INTO health_full_trial_receipt VALUES(?,?) ON CONFLICT DO NOTHING`, receipt, id)
		if e != nil {
			return false, e
		}
		claimed, e := lock.RowsAffected()
		if e != nil {
			return false, e
		}
		if claimed != 1 {
			return false, errV65ReceiptUsed
		}
	}
	if fp != "" {
		if _, e = tx.Exec(`INSERT INTO health_full_plan_identity VALUES(?,?)`, id, fp); e != nil {
			return false, e
		}
	}
	if batch != "" {
		if _, e = tx.Exec(`INSERT INTO health_full_batch VALUES(?,?)`, id, batch); e != nil {
			return false, e
		}
	}
	return true, tx.Commit()
}

func (s v65JobStore) history(now time.Time, days int, peak bool) ([]v65HistoryRow, error) {
	if days != 7 && days != 30 {
		return nil, errors.New("invalid history window")
	}
	query := `SELECT id,state,stamp,ended,bytes FROM health_full_runs WHERE stamp >= ? AND stamp <= ? AND state<>'running'`
	if peak {
		query += ` AND ((stamp+28800)%86400) >= 72000 AND ((stamp+28800)%86400) < 82800
			AND ended>=stamp AND ((ended+28800)%86400)<82800 AND ((ended+28800)/86400)=((stamp+28800)/86400)`
	}
	rows, e := s.db.Query(query+` ORDER BY stamp DESC,rowid DESC LIMIT 60`, now.AddDate(0, 0, -days).Unix(), now.Unix())
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := make([]v65HistoryRow, 0)
	for rows.Next() {
		var v v65HistoryRow
		if e = rows.Scan(&v.ID, &v.State, &v.Started, &v.Ended, &v.WireBytes); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func v65EntireEvening(r v65HistoryRow) bool {
	if r.Ended < r.Started {
		return false
	}
	first, last := time.Unix(r.Started, 0).In(v65Beijing), time.Unix(r.Ended, 0).In(v65Beijing)
	return first.YearDay() == last.YearDay() && first.Year() == last.Year() && first.Hour() >= 20 && last.Hour() < 23
}

func (s v65JobStore) compareLatency(current v65Job, days int, peak bool) (v65Comparison, error) {
	if days != 7 && days != 30 {
		return v65Comparison{}, errors.New("invalid comparison window")
	}
	out := v65Comparison{Reason: "current-incomplete"}
	if current.State != "complete" || current.Started <= 0 || current.Ended < current.Started {
		return out, nil
	}
	if peak && !v65EntireEvening(v65HistoryRow{Started: current.Started, Ended: current.Ended}) {
		out.Reason = "outside-peak"
		return out, nil
	}
	var fp string
	if e := s.db.QueryRow(`SELECT fingerprint FROM health_full_plan_identity WHERE run_id=?`, current.ID).Scan(&fp); e != nil {
		if errors.Is(e, sql.ErrNoRows) {
			out.Reason = "no-measurement-identity"
			return out, nil
		}
		return out, e
	}
	since := time.Unix(current.Started, 0).AddDate(0, 0, -days).Unix()
	query := `SELECT r.id,r.state,r.stamp,r.ended,r.bytes
		FROM health_full_runs r JOIN health_full_plan_identity p ON p.run_id=r.id
		WHERE r.state='complete' AND r.ended>0 AND r.ended<=? AND r.stamp>=? AND r.stamp<? AND p.fingerprint=?`
	if peak {
		query += ` AND ((r.stamp+28800)%86400)>=72000 AND ((r.stamp+28800)%86400)<82800
		AND ((r.ended+28800)%86400)<82800 AND ((r.ended+28800)/86400)=((r.stamp+28800)/86400)`
	}
	row := s.db.QueryRow(query+` ORDER BY r.stamp DESC,r.rowid DESC LIMIT 1`, current.Started, since, current.Started, fp)
	var before v65HistoryRow
	if e := row.Scan(&before.ID, &before.State, &before.Started, &before.Ended, &before.WireBytes); e != nil {
		if errors.Is(e, sql.ErrNoRows) {
			out.Reason = "no-comparable-run"
			return out, nil
		}
		return out, e
	}
	nowRows, e := s.evidence(current.ID)
	if e != nil {
		return out, e
	}
	oldRows, e := s.evidence(before.ID)
	if e != nil {
		return out, e
	}
	out.Latency = v65LatencyDeltas(nowRows, oldRows)
	if len(out.Latency) == 0 {
		out.Reason = "insufficient-comparable-samples"
		return out, nil
	}
	out.Available = true
	out.Reason = ""
	out.Previous = &before
	return out, nil
}

func v65LatencyDeltas(nowRows, oldRows []v65Evidence) []v65LatencyChange {
	var out []v65LatencyChange
	bySlot := map[string]*v65PublicLatency{}
	for _, r := range oldRows {
		if r.Latency != nil {
			bySlot[r.Slot] = r.Latency
		}
	}
	for _, r := range nowRows {
		a, b := r.Latency, bySlot[r.Slot]
		if a == nil || b == nil || a.Carrier != b.Carrier || a.Province != b.Province ||
			!a.Stats.Comparable || !b.Stats.Comparable ||
			a.Stats.Median == nil || b.Stats.Median == nil || a.Stats.P95 == nil || b.Stats.P95 == nil ||
			a.Stats.FailureRate == nil || b.Stats.FailureRate == nil {
			continue
		}
		out = append(out, v65LatencyChange{a.Province, a.Carrier,
			*a.Stats.Median - *b.Stats.Median, *a.Stats.P95 - *b.Stats.P95, *a.Stats.FailureRate - *b.Stats.FailureRate})
	}
	return out
}
