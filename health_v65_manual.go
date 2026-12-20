package main

import (
	"database/sql"
	"errors"
	"time"
)

// A local schema-2 policy grants repeatable, individually confirmed jobs.
// Reserve the whole run before any probes. An abnormal exit retains the
// reservation until the window rolls off, even across service restarts.
type v65ManualBudget struct{ Run, Day uint64 }

var errV65Daily = errors.New("insufficient rolling full-check allowance")

const v65Reservations = `CREATE TABLE IF NOT EXISTS health_full_reservations(
 run_id TEXT PRIMARY KEY, reserved INTEGER NOT NULL CHECK(reserved BETWEEN 1 AND 10000000000)
);`

type v65Reader interface{ QueryRow(string, ...any) *sql.Row }

func (b v65ManualBudget) available(db v65Reader, now time.Time) bool {
	if b.Run == 0 || b.Run > b.Day || b.Day > v65TrialMax {
		return false
	}
	var used uint64
	err := db.QueryRow(`SELECT COALESCE(SUM(CASE
 WHEN r.state='complete' OR (r.state='partial' AND r.stage=5 AND r.done=r.total AND r.total>0 AND r.bytes>0)
 THEN r.bytes ELSE max(x.reserved,r.bytes) END),0)
 FROM health_full_reservations x JOIN health_full_runs r ON x.run_id=r.id
 WHERE max(r.stamp,r.ended)>=?`, now.Add(-24*time.Hour).Unix()).Scan(&used)
	return err == nil && used <= b.Day-b.Run
}
