package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type HealthRun struct {
	OriginalSet                                       string `json:",omitempty"`
	Parent                                            string `json:",omitempty"`
	OriginalIDs, SelectedIDs                          []string
	Coverage                                          []HealthSlot
	Stats                                             HealthSummary
	Batch                                             string                 `json:",omitempty"`
	TargetSet                                         string                 `json:",omitempty"`
	External                                          []HealthExternalResult `json:",omitempty"`
	Paths                                             []HealthPath           `json:",omitempty"`
	ID, Mode, State, CatalogVersion, Family, Protocol string
	Started, Ended                                    int64
	Configured                                        int
	Network                                           NetworkSettings
	Results                                           []HealthMeasurement
}

func healthSchema(db *sql.DB) error {
	_, e := db.Exec(`CREATE TABLE IF NOT EXISTS health_runs (
 node TEXT NOT NULL, id TEXT NOT NULL, stamp INTEGER NOT NULL,
 token TEXT NOT NULL, payload BLOB NOT NULL,
 PRIMARY KEY(node,id), UNIQUE(node,token)) WITHOUT ROWID;
 CREATE INDEX IF NOT EXISTS health_recent ON health_runs(node,stamp DESC);
 CREATE TABLE IF NOT EXISTS health_cooldown(node TEXT PRIMARY KEY, stamp INTEGER NOT NULL);`)
	return e
}

func insertHealth(db *sql.DB, node, token string, r HealthRun) error {
	body, e := json.Marshal(r)
	if e != nil {
		return e
	}
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.Exec("INSERT INTO health_runs VALUES (?,?,?,?,?)", node, r.ID, r.Started, token, body); e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT INTO health_cooldown VALUES (?,?) ON CONFLICT(node) DO UPDATE SET stamp=excluded.stamp", node, r.Started); e != nil {
		return e
	}
	if _, e = tx.Exec(`DELETE FROM health_runs WHERE node=? AND (stamp<? OR id IN (
 SELECT id FROM health_runs WHERE node=? ORDER BY stamp DESC,id LIMIT -1 OFFSET 30))`, node, r.Started-90*day, node); e != nil {
		return e
	}
	return tx.Commit()
}

func updateHealth(db *sql.DB, node string, r HealthRun) error {
	body, e := json.Marshal(r)
	if e != nil {
		return e
	}
	if len(body) > 256*1024 {
		return errors.New("health result too large")
	}
	res, e := db.Exec("UPDATE health_runs SET payload=? WHERE node=? AND id=?", body, node, r.ID)
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e == nil && n != 1 {
		return sql.ErrNoRows
	}
	return e
}

func readHealth(rows *sql.Rows) ([]HealthRun, error) {
	defer rows.Close()
	out := []HealthRun{}
	for rows.Next() {
		var b []byte
		var r HealthRun
		if e := rows.Scan(&b); e != nil {
			return nil, e
		}
		if e := json.Unmarshal(b, &r); e != nil {
			return nil, e
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func listHealth(db *sql.DB, node string) ([]HealthRun, error) {
	rows, e := db.Query("SELECT payload FROM health_runs WHERE node=? AND stamp>=? ORDER BY stamp DESC,id LIMIT 30", node, time.Now().Unix()-90*day)
	if e != nil {
		return nil, e
	}
	return readHealth(rows)
}
func findHealth(db *sql.DB, node, id string, byToken bool) (HealthRun, error) {
	field := "id"
	if byToken {
		field = "token"
	}
	var b []byte
	var r HealthRun
	if e := db.QueryRow("SELECT payload FROM health_runs WHERE node=? AND "+field+"=?", node, id).Scan(&b); e != nil {
		return r, e
	}
	e := json.Unmarshal(b, &r)
	return r, e
}
func interruptHealth(db *sql.DB, node string) error {
	rows, e := db.Query("SELECT payload FROM health_runs WHERE node=?", node)
	if e != nil {
		return e
	}
	runs, e := readHealth(rows)
	if e != nil {
		return e
	}
	for _, r := range runs {
		if r.State != "running" {
			continue
		}
		r.State = "interrupted"
		r.Ended = time.Now().Unix()
		for i := range r.Results {
			if len(r.Results[i].Attempts) < healthAttempts {
				r.Results[i].Status = "interrupted"
			}
		}
		r.Stats = summarizeHealthRun(r)
		if e := updateHealth(db, node, r); e != nil {
			return e
		}
	}
	return nil
}

type HealthSummary struct {
	State                    string
	Started, Ended           int64
	Configured, Done, Failed int
}

func healthSummary(db *sql.DB, node string) (HealthSummary, error) {
	var b []byte
	var r HealthRun
	e := db.QueryRow("SELECT payload FROM health_runs WHERE node=? AND stamp>=? ORDER BY stamp DESC,id LIMIT 1", node, time.Now().Unix()-90*day).Scan(&b)
	if errors.Is(e, sql.ErrNoRows) {
		return HealthSummary{}, nil
	}
	if e != nil {
		return HealthSummary{}, e
	}
	if e = json.Unmarshal(b, &r); e != nil {
		return HealthSummary{}, e
	}
	return summarizeHealthRun(r), nil
}

type HealthSlot struct{ Province, Carrier string }

func summarizeHealthRun(r HealthRun) HealthSummary {
	v := HealthSummary{State: r.State, Started: r.Started, Ended: r.Ended, Configured: r.Configured}
	add := func(ok bool) {
		v.Done++
		if !ok {
			v.Failed++
		}
	}
	for _, m := range r.Results {
		if len(m.Attempts) == healthAttempts || r.State != "running" && len(m.Attempts) > 0 {
			add(m.Status == "success" && len(m.Attempts) == healthAttempts)
		}
	}
	v.Configured += len(r.Paths) + len(r.External)
	for _, p := range r.Paths {
		add(p.Status == "reached" || p.Status == "referenced")
	}
	for _, x := range r.External {
		add(x.Status == "success")
	}
	return v
}

func settleHealthRun(r *HealthRun) {
	if r.State == "running" {
		v := summarizeHealthRun(*r)
		switch {
		case v.Configured == 0:
			r.State = "complete"
		case v.Done == v.Configured && v.Failed == 0:
			r.State = "complete"
		case v.Done == v.Failed:
			r.State = "failed"
		default:
			r.State = "partial"
		}
	}
	r.Stats = summarizeHealthRun(*r)
}

func setHealthSelection(r *HealthRun, original, selected []HealthTarget) {
	for _, t := range original {
		r.OriginalIDs = append(r.OriginalIDs, t.ID)
		if t.Province != "" {
			r.Coverage = append(r.Coverage, HealthSlot{t.Province, t.Carrier})
		}
	}
	for _, t := range selected {
		r.SelectedIDs = append(r.SelectedIDs, t.ID)
	}
}
