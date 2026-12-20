//go:build linux

package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

type v65RetrySlot struct {
	ordinal int
	target  v65Target
}

type v65RetrySummary struct {
	SourceRun         string
	Retried, Complete int
	WireBytes         uint64
	Disposition       string
	Evidence          []v65Evidence
}

// Older reports redact endpoint identities and their private fingerprint
// sorts targets. For such a report retry only an entirely failed, complete
// international stage; we must not guess which peer an ordinal represented
// if a future operator reorders the approved policy.
func v65FailedInternational(targets []v65Target, old []v65Evidence) ([]v65RetrySlot, error) {
	var international []v65Target
	for _, t := range targets {
		if t.Kind == "international" {
			international = append(international, t)
		}
	}
	if len(international) < 8 || len(international) > 10 {
		return nil, errV65Approval
	}
	slots := make(map[string]int, len(international))
	for i := range international {
		slots[fmt.Sprintf("%02d", i+1)] = i
	}
	var out []v65RetrySlot
	for _, e := range old {
		if e.Stage != 5 || e.Speed == nil {
			continue
		}
		i, ok := slots[e.Slot]
		if !ok {
			return nil, errV65Approval
		}
		delete(slots, e.Slot)
		switch e.Speed.Status {
		case "complete":
			return nil, errV65Approval
		case "measurement-failed", "warmup-failed", "sample-failed", "site-budget", "invalid-sample", "timeout":
			out = append(out, v65RetrySlot{i + 1, international[i]})
		default:
			return nil, errV65Approval
		}
	}
	if len(slots) != 0 || len(out) == 0 {
		return nil, errV65Approval
	}
	return out, nil
}

func v65RetryInternational(ctx context.Context, policyPath, dbPath, id string, out io.Writer) error {
	if ctx == nil || ctx.Err() != nil || os.Geteuid() == 0 || !healthToken.MatchString(id) ||
		!filepath.IsAbs(dbPath) || filepath.Clean(dbPath) != dbPath || out == nil {
		return errV65Approval
	}
	info, e := os.Lstat(dbPath)
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&022 != 0 {
		return errV65Approval
	}
	cfg, e := v65OpenLiveConfig(policyPath)
	if e != nil {
		return e
	}
	w, e := v65PrepareLive(ctx, cfg)
	if e != nil {
		return e
	}
	u := url.URL{Scheme: "file", Path: dbPath, RawQuery: "mode=rw&_busy_timeout=1000&_txlock=immediate"}
	db, e := sql.Open("sqlite3", u.String())
	if e != nil {
		return e
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	s := v65JobStore{db}
	old, e := s.read(id)
	if e != nil || old.State != "partial" || old.Stage != 5 || old.Total != old.Done ||
		cfg.Approval.VerifiedOn.Unix() <= old.Ended || cfg.Approval.BidirectionalLimit > v65TrialMax-old.Bytes {
		return errV65Approval
	}
	var fingerprint string
	if e := db.QueryRow("SELECT fingerprint FROM health_full_plan_identity WHERE run_id=?", id).Scan(&fingerprint); e != nil ||
		fingerprint != v65LiveFingerprint(cfg, w) {
		return errV65Approval
	}
	rows, e := s.evidence(id)
	if e != nil {
		return e
	}
	slots, e := v65FailedInternational(w.plan.Targets, rows)
	if e != nil {
		return e
	}
	var reserved uint64
	for _, row := range slots {
		n, e := w.speed.(v65WireReservation).wireReservation(row.target, w.limits)
		if e != nil || n > (w.plan.Budget-w.reserve-reserved)/2 {
			return errV65Approval
		}
		reserved += 2 * n
	}
	baseline, e := w.meter()
	if e != nil || !cfg.Approval.valid(time.Now()) {
		return errV65TrialStop
	}
	if e := v65ClaimInternationalRetry(ctx, db, id, v65ReceiptKey(cfg.Approval)); e != nil {
		return e
	}
	gate := newV65TrafficGate(baseline, w.plan.Budget, w.reserve)
	result := v65RetrySummary{SourceRun: id, Disposition: "partial"}
	defer func() { _ = json.NewEncoder(out).Encode(result) }()
	run, cancel := context.WithTimeout(ctx, v65JobTimeout)
	defer cancel()
	for _, slot := range slots {
		if e := run.Err(); e != nil {
			return e
		}
		row := v65MeasureThroughput(run, slot.target, w.limits, &gate, w.meter, w.warning, w.speed)
		evidence, e := v65SafeThroughput(5, slot.ordinal, "", row)
		if e != nil {
			return e
		}
		result.Retried++
		result.Evidence = append(result.Evidence, evidence)
		if row.Status == "complete" && row.Upload != nil && row.Download != nil {
			result.Complete++
		}
		now, e := w.meter()
		if e != nil {
			return errV65TrialStop
		}
		used, _, stop := gate.observe(now)
		if !gate.Valid {
			return errV65TrialStop
		}
		result.WireBytes = used
		if stop || row.Status == "traffic-budget" || row.Status == "traffic-meter-unavailable" {
			return errV65TrialStop
		}
	}
	if result.Complete != len(slots) {
		return errors.New("one or more international retests did not qualify")
	}
	result.Disposition = "complete"
	return nil
}

func v65ClaimInternationalRetry(ctx context.Context, db *sql.DB, id, receipt string) error {
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var running int
	if e := tx.QueryRow("SELECT count(*) FROM health_full_runs WHERE state='running'").Scan(&running); e != nil || running != 0 {
		return errV65ProbeBusy
	}
	if _, e := tx.Exec("CREATE TABLE IF NOT EXISTS health_full_bandwidth_retries (source_run_id TEXT PRIMARY KEY, receipt TEXT NOT NULL UNIQUE, accepted_at INTEGER NOT NULL)"); e != nil {
		return e
	}
	claim, e := tx.Exec("INSERT INTO health_full_bandwidth_retries VALUES(?,?,?) ON CONFLICT DO NOTHING", id, receipt, time.Now().Unix())
	if e != nil {
		return e
	}
	if v65RequireWrite(claim, nil) != nil {
		return errV65ReceiptUsed
	}
	claim, e = tx.Exec("INSERT INTO health_full_trial_receipt VALUES(?,?) ON CONFLICT DO NOTHING", receipt, id)
	if e != nil {
		return e
	}
	if v65RequireWrite(claim, nil) != nil {
		return errV65ReceiptUsed
	}
	return tx.Commit()
}
