package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"time"
)

// Per-node metadata belongs on the main server only. Empty plan = measured
// calendar-month traffic with no invented allowance, reset or due date.
type Plan struct {
	Bandwidth, Role, Country string
	AutoRenew                bool
	Price, Region            string
	LimitGB                  float64
	ResetDay                 int
	UTCOffsetMinutes         *int
	ExpiresOn                string
	Mode                     string
}

func (p Plan) validate() error {
	if len(p.Bandwidth) > 40 || len(p.Role) > 32 || (p.Country != "" && (len(p.Country) != 2 || p.Country[0] < 'A' || p.Country[0] > 'Z' || p.Country[1] < 'A' || p.Country[1] > 'Z')) {
		return fmt.Errorf("invalid display fields")
	}
	if len(p.Price) > 64 || len(p.Region) > 96 || p.ResetDay < 0 || p.ResetDay > 31 || p.LimitGB < 0 || p.LimitGB > 1e9 ||
		(p.UTCOffsetMinutes != nil && (*p.UTCOffsetMinutes < -720 || *p.UTCOffsetMinutes > 840)) ||
		(p.Mode != "" && p.Mode != "both" && p.Mode != "tx" && p.Mode != "rx") {
		return fmt.Errorf("invalid traffic plan")
	}
	if p.ExpiresOn != "" {
		_, err := time.Parse("2006-01-02", p.ExpiresOn)
		return err
	}
	return nil
}

type Usage struct {
	Gap                              bool `json:",omitempty"`
	Measured                         float64
	Calibration                      *Calibration `json:",omitempty"`
	From, Until                      int64
	ResetDay                         int
	Offset                           int
	Mode                             string
	ExpiryDays                       *int
	Upload, Download, Used, Forecast *float64
	Limit                            float64
	Minutes, Expected                int
}

func (p Plan) window(now int64) Usage {
	u := Usage{Limit: p.LimitGB * 1e9, ResetDay: p.ResetDay, Mode: p.Mode, Offset: 480}
	if u.Mode == "" {
		u.Mode = "both"
	}
	if p.UTCOffsetMinutes != nil {
		u.Offset = *p.UTCOffsetMinutes
	}
	loc := time.FixedZone("billing", u.Offset*60)
	t := time.Unix(now, 0).In(loc)
	midnight := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	if p.ExpiresOn != "" {
		e, err := time.ParseInLocation("2006-01-02", p.ExpiresOn, loc)
		if err == nil {
			if p.AutoRenew && e.Before(midnight) {
				for _, month := range []time.Month{t.Month(), t.Month() + 1} {
					last := time.Date(t.Year(), month+1, 0, 0, 0, 0, 0, loc).Day()
					x := time.Date(t.Year(), month, min(e.Day(), last), 0, 0, 0, 0, loc)
					if !x.Before(midnight) {
						e = x
						break
					}
				}
			}
			n := int((e.Unix() - midnight.Unix()) / day)
			u.ExpiryDays = &n
		}
	}
	reset := func(delta int) int64 {
		month := t.Month() + time.Month(delta)
		last := time.Date(t.Year(), month+1, 0, 0, 0, 0, 0, loc).Day()
		return time.Date(t.Year(), month, min(max(1, p.ResetDay), last), 0, 0, 0, 0, loc).Unix()
	}
	u.From, u.Until = reset(0), reset(1)
	if now < u.From {
		u.From, u.Until = reset(-1), u.From
	}
	return u
}
func usage(db *sql.DB, id string, p Plan, end int64) (Usage, error) {
	u := p.window(end)
	u.Expected = int((end - u.From) / 60)
	// Counter deltas represent intervals ending at their minute timestamps.
	// Count a boundary interval only once, in the preceding period.
	recent := max(u.From, end-7*day)
	var sum, rate float64
	count := 0
	for _, k := range []string{"tx", "rx"} {
		var v, w *float64
		var n int
		err := db.QueryRow(`SELECT sum(total),sum(CASE WHEN stamp>? THEN total END),count(*)
    FROM samples WHERE node=? AND series=? AND span=60 AND stamp>? AND stamp<=?`, recent, id, k+"Bytes", u.From, end).Scan(&v, &w, &n)
		if err != nil {
			return u, err
		}
		if k == "tx" {
			u.Upload = v
		} else {
			u.Download = v
		}
		if u.Mode == "both" || u.Mode == k {
			if count == 0 || u.Minutes > n {
				u.Minutes = n
			}
			count++
			if v != nil {
				sum += *v
			}
			if w != nil {
				rate += *w
			}
		}
	}
	if u.Minutes > 0 {
		u.Used = number(sum)
		if u.Limit > 0 && end-recent >= day && u.Minutes*100 >= u.Expected*98 {
			u.Forecast = number(sum + rate*float64(u.Until-end)/float64(end-recent))
		}
	}
	u.Measured = sum
	var data []byte
	err := db.QueryRow("SELECT body FROM calibration WHERE node=? AND start=? AND mode=?", id, u.From, u.Mode).Scan(&data)
	if err == nil {
		var c Calibration
		if e := json.Unmarshal(data, &c); e != nil {
			return u, e
		}
		u.apply(&c)
	} else if err != sql.ErrNoRows {
		return u, err
	}
	return u, nil
}

type Mini struct {
	Values                   [96]*float64
	Failures                 [96]int
	Attempts, Failed, Streak int
}
type Overview struct {
	From, To, Step int64
	Series         map[string]Mini
	Usage          Usage
}

func mini(db *sql.DB, id, k string, end int64) (m Mini, err error) {
	rows, err := db.Query(`SELECT stamp,total,valid FROM samples
 WHERE node=? AND series=? AND span=60 AND stamp>? AND stamp<=? ORDER BY stamp`, id, k, end-day, end)
	if err != nil {
		return m, err
	}
	defer rows.Close()
	var sums [96]float64
	var ns [96]int
	var prev int64
	for rows.Next() {
		var t int64
		var v float64
		var ok int
		if err = rows.Scan(&t, &v, &ok); err != nil {
			return m, err
		}
		i := 95 - int((end-t)/900)
		m.Attempts++
		if t-prev != 60 || ok > 0 {
			m.Streak = 0
		}
		if ok == 0 {
			m.Failures[i]++
			m.Failed++
			m.Streak++
		} else {
			sums[i] += v
			ns[i]++
		}
		prev = t
	}
	if end-prev > 60 {
		m.Streak = 0
	}
	for i, n := range ns {
		if n > 0 {
			m.Values[i] = number(sums[i] / float64(n))
		}
	}
	return m, rows.Err()
}
func (s *server) overview(id string, now int64) (o Overview, err error) {
	end := now / 60 * 60
	o = Overview{From: end - day + 60, To: end, Step: 900, Series: map[string]Mini{}}
	s.mu.Lock()
	node, ok := s.nodes[id]
	s.mu.Unlock()
	if !ok {
		return o, fmt.Errorf("unknown node")
	}
	keys := []string{"cpu", "mem", "disk"}
	for k := range node.Probes {
		keys = append(keys, k)
	}
	for _, k := range keys {
		m, e := mini(s.db, id, k, end)
		if e != nil {
			return o, e
		}
		o.Series[k] = m
	}
	o.Usage, err = usage(s.db, id, s.cfg.Plans[id], end)
	return o, err
}
func (s *server) home(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("node")
	s.mu.Lock()
	_, ok := s.nodes[id]
	s.mu.Unlock()
	if !ok {
		w.WriteHeader(400)
		return
	}
	o, e := s.overview(id, time.Now().Unix())
	if e != nil {
		w.WriteHeader(500)
		return
	}
	jsonOut(w, o)
}

type ProbeStats struct {
	Attempts, Failed               int
	Mean, Minimum, Maximum, Jitter *float64
}

// Measure variation only between adjacent successful minute probes.
func probeStats(db *sql.DB, id, k string, from, to int64) (out ProbeStats, err error) {
	rows, e := db.Query("SELECT stamp,total,valid FROM samples WHERE node=? AND series=? AND span=60 AND stamp BETWEEN ? AND ? ORDER BY stamp", id, k, from, to)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	var prev int64
	var sum, peak, jitter, last float64
	var pairs int
	for rows.Next() {
		var t int64
		var v float64
		var ok int
		if err = rows.Scan(&t, &v, &ok); err != nil {
			return out, err
		}
		out.Attempts++
		if ok == 0 {
			out.Failed++
			prev = 0
			continue
		}
		if prev != 0 && t-prev == 60 {
			pairs++
			jitter += math.Abs(v - last)
		}
		if out.Minimum == nil || v < *out.Minimum {
			out.Minimum = number(v)
		}
		sum += v
		peak = max(v, peak)
		last = v
		prev = t
	}
	if n := out.Attempts - out.Failed; n > 0 {
		out.Mean = number(sum / float64(n))
		out.Maximum = number(peak)
	}
	if pairs > 0 {
		out.Jitter = number(jitter / float64(pairs))
	}
	return out, rows.Err()
}
