package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type HealthRun struct {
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
	_, e = db.Exec("UPDATE health_runs SET payload=? WHERE node=? AND id=?", body, node, r.ID)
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
	v := HealthSummary{State: r.State, Started: r.Started, Ended: r.Ended, Configured: r.Configured}
	for _, m := range r.Results {
		if len(m.Attempts) == healthAttempts || r.State != "running" {
			v.Done++
			if m.Status != "success" {
				v.Failed++
			}
		}
	}
	return v, nil
}
