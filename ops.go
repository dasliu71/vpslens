package main

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Event struct {
	Node, Label string
	Start, Stop int64
}

func (s *server) events(w http.ResponseWriter, r *http.Request) {
	list := []Event{}
	rows, e := s.db.Query("SELECT node,label,start,stop FROM events ORDER BY (stop=0) DESC,start DESC LIMIT 150")
	if e != nil {
		w.WriteHeader(500)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var a Event
		if rows.Scan(&a.Node, &a.Label, &a.Start, &a.Stop) == nil && s.known(a.Node) {
			list = append(list, a)
		}
	}
	jsonOut(w, list)
}
func transition(db *sql.DB, id string, state map[string]bool, now int64) error {
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	rows, e := tx.Query("SELECT label FROM events WHERE node=? AND stop=0", id)
	if e != nil {
		return e
	}
	open := map[string]bool{}
	for rows.Next() {
		var k string
		if e = rows.Scan(&k); e != nil {
			rows.Close()
			return e
		}
		open[k] = true
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return e
	}
	for k := range open {
		if !state[k] {
			if _, e = tx.Exec("UPDATE events SET stop=? WHERE node=? AND label=? AND stop=0", now, id, k); e != nil {
				return e
			}
		}
	}
	for k, on := range state {
		if on && !open[k] {
			if _, e = tx.Exec("INSERT OR IGNORE INTO events(node,label,start) VALUES(?,?,?)", id, k, now); e != nil {
				return e
			}
		}
	}
	return tx.Commit()
}
func (s *server) watch(ctx context.Context) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	level := s.cfg.AlertPercent
	if level == 0 {
		level = 90
	}
	for {
		select {
		case <-ctx.Done():
			return
		case t := <-tick.C:
			for _, n := range s.list(t.Unix()) {
				a := map[string]bool{"主机未上报": !n.Online}
				if n.Online {
					for k, l := range map[string]string{"cpu": "CPU", "mem": "内存", "disk": "存储"} {
						var high int
						s.db.QueryRow("SELECT count(*) FROM samples WHERE node=? AND series=? AND span=60 AND stamp>? AND valid=1 AND total>=?", n.Name, k, t.Unix()/60*60-180, level).Scan(&high)
						if high >= 3 {
							a[fmt.Sprintf("%s 连续 3 分钟达到 %d%%", l, level)] = true
						}
					}
					for k := range n.Probes {
						if t.Unix()-n.Checked > 90 {
							a["探测数据已过期"] = true
							continue
						}
						var failures int
						s.db.QueryRow("SELECT count(*) FROM samples WHERE node=? AND series=? AND span=60 AND stamp>? AND valid=0", n.Name, k, n.Checked/60*60-180).Scan(&failures)
						if failures >= 3 {
							a[k+" 连续 3 次失败"] = true
						}
						var sustained int
						s.db.QueryRow(`SELECT count(*) FROM samples WHERE node=? AND series=? AND span=60 AND stamp>? AND valid=1 AND total>(SELECT CASE WHEN count(*)>=60 THEN max(avg(total)*1.5,avg(total)+30) END FROM samples WHERE node=? AND series=? AND span=60 AND stamp BETWEEN ? AND ? AND valid=1)`, n.Name, k, n.Checked/60*60-180, n.Name, k, n.Checked-day, n.Checked-181).Scan(&sustained)
						if sustained >= 3 {
							a[k+" 延迟持续升高"] = true
						}
					}
				}
				if u, e := usage(s.db, n.Name, s.cfg.Plans[n.Name], t.Unix()/60*60); e == nil {
					if u.Limit > 0 && u.Used != nil && *u.Used >= u.Limit {
						a["已达到流量额度"] = true
					} else if u.Forecast != nil && *u.Forecast > u.Limit {
						a["预计流量超额"] = true
					}
					if u.ExpiryDays != nil {
						for _, v := range []int{0, 1, 3, 7} {
							if *u.ExpiryDays <= v {
								a[fmt.Sprintf("套餐距到期 ≤ %d 天", v)] = true
								break
							}
						}
					}
				}
				transition(s.db, n.Name, a, t.Unix())
			}
		}
	}
}

type Comparison struct {
	Node                    string
	N, Failed               int
	Median, P95             *float64
	Trend                   [48]*float64
	Planned                 int
	Paired                  int
	PairedMedian, PairedP95 *float64
}

func compare(db *sql.DB, id, key string, now, days int64, peak bool) (c Comparison, e error) {
	c.Node = id
	c.Planned = int(days) * 1440
	if peak {
		c.Planned = int(days) * 180
	}
	end := now / 60 * 60
	start := end - days*day
	rows, e := db.Query("SELECT stamp,total,valid FROM samples WHERE node=? AND series=? AND span=60 AND stamp>? AND stamp<=?", id, key, start, end)
	if e != nil {
		return c, e
	}
	defer rows.Close()
	var values []float64
	var sums [48]float64
	var counts [48]int
	for rows.Next() {
		var stamp int64
		var v float64
		var n int
		if e = rows.Scan(&stamp, &v, &n); e != nil {
			return c, e
		}
		hour := (stamp/3600 + 8) % 24
		if peak && (hour < 20 || hour >= 23) {
			continue
		}
		c.N++
		if n == 0 {
			c.Failed++
			continue
		}
		values = append(values, v)
		i := (stamp - start - 1) * 48 / (days * day)
		sums[i] += v
		counts[i]++
	}
	for i, n := range counts {
		if n != 0 {
			c.Trend[i] = number(sums[i] / float64(n))
		}
	}
	if len(values) > 0 {
		sort.Float64s(values)
		c.Median = number((values[(len(values)-1)/2] + values[len(values)/2]) / 2)
		c.P95 = number(values[int(math.Ceil(.95*float64(len(values))))-1])
	}
	return c, rows.Err()
}

// Match successful minutes for a comparable set, while retaining the full
// planned denominator. The per-node independent summaries remain visible.
func pairComparisons(db *sql.DB, list []Comparison, nodes []Node, key string, now, days int64, peak bool) error {
	if !validKey(key) {
		return nil
	}
	fingerprints := map[string]string{}
	for _, n := range nodes {
		fingerprints[n.Name] = n.Info.Targets[key]
	}
	var group []int
	var fingerprint string
	for i, r := range list {
		if r.N*5 < r.Planned*4 || r.N-r.Failed < 30 {
			continue
		}
		f := fingerprints[r.Node]
		if f == "" {
			continue
		}
		if fingerprint == "" {
			fingerprint = f
		}
		if f != fingerprint {
			return nil
		}
		group = append(group, i)
	}
	if len(group) < 2 || len(group) > 8 {
		return nil
	}
	end := now / 60 * 60
	start := end - days*day
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(group)), ",")
	args := []any{key, start, end}
	for _, i := range group {
		args = append(args, list[i].Node)
	}
	args = append(args, len(group))
	filter := ""
	if peak {
		filter = " AND ((stamp/3600+8)%24)>=20 AND ((stamp/3600+8)%24)<23"
	}
	query := "WITH common AS (SELECT stamp FROM samples WHERE series=? AND span=60 AND stamp>? AND stamp<=? AND valid>0 AND node IN (" + placeholders + ")" + filter + " GROUP BY stamp HAVING COUNT(*)=?) SELECT total FROM samples WHERE node=? AND series=? AND span=60 AND stamp IN (SELECT stamp FROM common) ORDER BY total"
	for _, i := range group {
		aa := append(append([]any{}, args...), list[i].Node, key)
		rows, e := db.Query(query, aa...)
		if e != nil {
			return e
		}
		values := []float64{}
		for rows.Next() {
			var v float64
			if e = rows.Scan(&v); e != nil {
				rows.Close()
				return e
			}
			values = append(values, v)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return e
		}
		r := &list[i]
		r.Paired = len(values)
		if len(values) > 0 {
			r.PairedMedian = number((values[(len(values)-1)/2] + values[len(values)/2]) / 2)
			r.PairedP95 = number(values[int(math.Ceil(.95*float64(len(values))))-1])
		}
	}
	return nil
}
func (s *server) compareAPI(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	days, _ := strconv.ParseInt(q.Get("days"), 10, 64)
	key := q.Get("metric")
	if days != 1 && days != 7 && days != 30 || !validKey(key) && key != "cpu" && key != "mem" && key != "disk" && key != "tx" && key != "rx" {
		w.WriteHeader(400)
		return
	}
	now := time.Now().Unix()
	list := []Comparison{}
	nodes := s.list(now)
	for _, n := range nodes {
		if r.Context().Err() != nil {
			return
		}
		row, e := compare(s.db, n.Name, key, now, days, q.Get("peak") == "1")
		if e != nil {
			w.WriteHeader(500)
			return
		}
		list = append(list, row)
	}
	if e := pairComparisons(s.db, list, nodes, key, now, days, q.Get("peak") == "1"); e != nil {
		w.WriteHeader(500)
		return
	}
	jsonOut(w, list)
}
