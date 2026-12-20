package main

import (
	"database/sql"
	"errors"
	"time"
)

const v65JobTable = `CREATE TABLE IF NOT EXISTS health_full_runs (
	id TEXT PRIMARY KEY,
	stamp INTEGER NOT NULL,
	updated INTEGER NOT NULL,
	ended INTEGER NOT NULL DEFAULT 0,
	stage INTEGER NOT NULL DEFAULT 1 CHECK(stage BETWEEN 1 AND 5),
	done INTEGER NOT NULL DEFAULT 0 CHECK(done >= 0),
	total INTEGER NOT NULL DEFAULT 0 CHECK(total >= done),
	bytes INTEGER NOT NULL DEFAULT 0 CHECK(bytes BETWEEN 0 AND 10000000000),
	state TEXT NOT NULL CHECK(state IN ('running','complete','partial','failed','cancelled','interrupted')),
	rev INTEGER NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX IF NOT EXISTS health_full_one_running
	ON health_full_runs (state) WHERE state='running';`

type v65Job struct {
	ID                      string
	Started, Updated, Ended int64
	Stage, Done, Total      int
	Bytes                   uint64
	State                   string
	Revision                int64
}

type v65JobStore struct{ db *sql.DB }

var errV65Stale = errors.New("full check progress is stale")

func (s v65JobStore) initialize() error {
	_, err := s.db.Exec(v65JobTable + v65EvidenceTable + v65HistoryTables + v65PairTable + v65Reservations)
	return err
}

func (s v65JobStore) start(id string, at time.Time) (bool, error) {
	return s.startWithFingerprint(id, "", at)
}

func (s v65JobStore) setProgress(previous v65Job, stage, done, total int, used uint64, at time.Time) error {
	if previous.State != "running" || stage < previous.Stage || stage > previous.Stage+1 || stage > 5 || stage < 1 ||
		done < 0 || total < done || total > 512 || used < previous.Bytes || used > v65TrialMax ||
		stage == previous.Stage && (done < previous.Done || previous.Total != 0 && total != previous.Total) {
		return errors.New("invalid full check progress")
	}
	res, err := s.db.Exec(`UPDATE health_full_runs
		SET stage=?,done=?,total=?,bytes=?,updated=max(updated,?),rev=rev+1
		WHERE id=? AND rev=? AND state='running'`, stage, done, total, used, at.Unix(), previous.ID, previous.Revision)
	return v65RequireWrite(res, err)
}

func (s v65JobStore) finish(previous v65Job, state string, at time.Time) error {
	switch state {
	case "complete":
		if previous.Stage != 5 || previous.Total == 0 || previous.Done != previous.Total {
			return errors.New("completed full check requires finished final stage")
		}
	case "partial", "failed", "cancelled", "interrupted":
	default:
		return errors.New("invalid full check status")
	}
	res, err := s.db.Exec(`UPDATE health_full_runs SET state=?,updated=max(updated,?),ended=max(updated,?),rev=rev+1
		WHERE id=? AND rev=? AND state='running'`, state, at.Unix(), at.Unix(), previous.ID, previous.Revision)
	return v65RequireWrite(res, err)
}

func v65RequireWrite(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errV65Stale
	}
	return nil
}

func (s v65JobStore) read(id string) (v65Job, error) {
	var out v65Job
	query := `SELECT id, stamp, updated, ended, stage, done, total, bytes, state, rev FROM health_full_runs`
	var row *sql.Row
	if id == "" {
		row = s.db.QueryRow(query + ` ORDER BY stamp DESC, rowid DESC LIMIT 1`)
	} else {
		row = s.db.QueryRow(query+` WHERE id=?`, id)
	}
	err := row.Scan(&out.ID, &out.Started, &out.Updated, &out.Ended, &out.Stage, &out.Done, &out.Total, &out.Bytes, &out.State, &out.Revision)
	return out, err
}

// Only invoke on process start, before starting a worker. Restart recovery
// keeps the last durable progress and never silently restarts a bandwidth test.
func (s v65JobStore) recover(at time.Time) error {
	_, err := s.db.Exec(`UPDATE health_full_runs SET state='interrupted',updated=max(updated,?),ended=max(updated,?),rev=rev+1 WHERE state='running'`, at.Unix(), at.Unix())
	return err
}
