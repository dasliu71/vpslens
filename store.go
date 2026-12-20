package main

import (
	"database/sql"
	"fmt"
	"math"
	"sort"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

const day int64 = 86400

// Only one observation per node, series and UTC minute. The two coarser
// levels are updated only if the raw insert succeeded in this transaction.
func openDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite3", path+"?_journal_mode=WAL&_busy_timeout=5000&_synchronous=NORMAL")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS samples (
 node TEXT NOT NULL, series TEXT NOT NULL, span INTEGER NOT NULL,
 stamp INTEGER NOT NULL, total REAL NOT NULL, valid INTEGER NOT NULL, attempts INTEGER NOT NULL,
 PRIMARY KEY(node,series,span,stamp)) WITHOUT ROWID;
 CREATE INDEX IF NOT EXISTS expiry ON samples(span,stamp);`)
	if err != nil {
		db.Close()
		return nil, err
	}
	if e := schema(db); e != nil {
		db.Close()
		return nil, e
	}
	if e := healthSchema(db); e != nil {
		db.Close()
		return nil, e
	}
	return db, nil
}

type Values map[string]*float64

func number(f float64) *float64 { return &f }
func save(db *sql.DB, id string, t int64, values Values) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, v := range values {
		x, n := 0., 0
		if v != nil {
			x = *v
			n = 1
		}
		res, err := tx.Exec("INSERT OR IGNORE INTO samples VALUES (?,?,60,?,?,?,1)", id, k, t/60*60, x, n)
		if err != nil {
			return err
		}
		count, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if count == 0 {
			continue
		}
		for _, span := range []int64{3600, day} {
			_, err = tx.Exec(`INSERT INTO samples VALUES (?,?,?,?,?,?,1)
    ON CONFLICT(node,series,span,stamp) DO UPDATE SET
    total=total+excluded.total,valid=valid+excluded.valid,attempts=attempts+1`, id, k, span, t/span*span, x, n)
			if err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
func expire(db *sql.DB, t time.Time) error {
	_, err := db.Exec("DELETE FROM samples WHERE (span=60 AND stamp<?) OR (span=3600 AND stamp<?)", t.Unix()/60*60-90*day, t.UTC().AddDate(-2, 0, 0).Unix()/3600*3600)
	if err != nil {
		return err
	}
	for _, q := range []string{"DELETE FROM sessions WHERE expires<=?", "DELETE FROM speeds WHERE stamp<?", "DELETE FROM traces WHERE stamp<?", "DELETE FROM events WHERE stop>0 AND stop<?"} {
		cutoff := t.Unix() - 90*day
		if q == "DELETE FROM sessions WHERE expires<=?" {
			cutoff = t.Unix()
		}
		if _, err = db.Exec(q, cutoff); err != nil {
			return err
		}
	}
	return nil
}

type Point struct {
	T int64
	V *float64
}
type Stats struct {
	N, Attempts   int
	P95, P50, P99 *float64
}
type History struct {
	Probe          *ProbeStats
	From, To, Step int64
	Points         []Point
	Week, Month    Stats
	Traffic        Values
}

func p95(nums []float64) *float64 {
	if len(nums) == 0 {
		return nil
	}
	sort.Float64s(nums)
	return number(nums[int(math.Ceil(.95*float64(len(nums))))-1])
}
func percentiles(db *sql.DB, id, k string, end int64) (Stats, Stats, error) {
	var a, b Stats
	var week, month []float64
	rows, err := db.Query("SELECT stamp,total,valid FROM samples WHERE node=? AND series=? AND span=60 AND stamp>? AND stamp<=?", id, k, end-30*day, end)
	if err != nil {
		return a, b, err
	}
	defer rows.Close()
	for rows.Next() {
		var t int64
		var v float64
		var n int
		if err = rows.Scan(&t, &v, &n); err != nil {
			return a, b, err
		}
		b.Attempts++
		if n > 0 {
			month = append(month, v)
		}
		if t > end-7*day {
			a.Attempts++
			if n > 0 {
				week = append(week, v)
			}
		}
	}
	if err = rows.Err(); err != nil {
		return a, b, err
	}
	a.N = len(week)
	b.N = len(month)
	a.P95 = p95(week)
	b.P95 = p95(month)
	for stats, ns := range map[*Stats][]float64{&a: week, &b: month} {
		if len(ns) > 0 {
			stats.P50 = number(ns[(len(ns)-1)/2])
			stats.P99 = number(ns[int(math.Ceil(.99*float64(len(ns))))-1])
		}
	}
	return a, b, nil
}
func history(db *sql.DB, id, k, r string, now int64) (h History, err error) {
	// range, source granularity, plotting granularity
	opt, ok := map[string][3]int64{"1h": {3600, 60, 60}, "24h": {day, 60, 300}, "7d": {7 * day, 3600, 3600}, "30d": {30 * day, 3600, 3 * 3600}, "1y": {365 * day, day, day}}[r]
	if !ok {
		return h, fmt.Errorf("invalid range")
	}
	h.Step = opt[2]
	h.To = now / h.Step * h.Step
	if r == "24h" {
		h.To = now / 60 * 60
	}
	h.From = h.To - opt[0] + h.Step
	start := h.From
	if r == "24h" {
		start = h.To - day + 60
	}
	if validKey(k) && r != "1y" {
		stats, e := probeStats(db, id, k, start, now)
		if e != nil {
			return h, e
		}
		h.Probe = &stats
	}
	h.Points = []Point{}
	rows, err := db.Query(`SELECT ?+((stamp-?)/?)*? AS bucket,sum(total),sum(valid) FROM samples
 WHERE node=? AND series=? AND span=? AND stamp BETWEEN ? AND ? GROUP BY bucket ORDER BY bucket`, h.From, start, h.Step, h.Step, id, k, opt[1], start, now)
	if err != nil {
		return h, err
	}
	for rows.Next() {
		var p Point
		var sum float64
		var n int
		if err = rows.Scan(&p.T, &sum, &n); err != nil {
			rows.Close()
			return h, err
		}
		if n > 0 {
			p.V = number(sum / float64(n))
		}
		h.Points = append(h.Points, p)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return h, err
	}
	h.Week, h.Month, err = percentiles(db, id, k, now/60*60)
	if err != nil {
		return h, err
	}
	h.Traffic = Values{}
	// Last 24h, independent of the chart selection and of provider billing.
	for _, key := range []string{"rxBytes", "txBytes"} {
		var val *float64
		err = db.QueryRow("SELECT sum(total) FROM samples WHERE node=? AND series=? AND span=60 AND stamp>? AND stamp<=?", id, key, now/60*60-day, now).Scan(&val)
		if err != nil {
			return h, err
		}
		h.Traffic[key] = val
	}
	return h, nil
}
