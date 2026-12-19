package main

import (
	"encoding/json"
	"net/http"
	"time"
)

// A provider reading replaces the local total at the moment of calibration.
// The local snapshot includes bytes since the last minute commit.
type Calibration struct {
	At           int64
	Minutes      int
	Bytes, Local float64
}

func (u *Usage) apply(c *Calibration) {
	if c == nil {
		return
	}
	u.Calibration = c
	// Leave room for one interval currently in flight. Do not silently treat
	// long gaps after the provider reading as zero traffic.
	elapsed := u.Expected - int((c.At-u.From)/60)
	u.Gap = elapsed > u.Minutes-c.Minutes+1
	delta := c.Bytes - c.Local
	u.Used = number(c.Bytes + max(0, u.Measured-c.Local))
	if u.Forecast != nil {
		u.Forecast = number(max(*u.Used, *u.Forecast+delta))
	}
}
func (u Usage) live(extra Values) Usage {
	for _, k := range []string{"tx", "rx"} {
		d := extra[k+"Bytes"]
		if d == nil {
			continue
		}
		ptr := &u.Upload
		if k == "rx" {
			ptr = &u.Download
		}
		v := *d
		if *ptr != nil {
			v += **ptr
		}
		*ptr = number(v)
		if u.Mode == "both" || u.Mode == k {
			u.Measured += *d
			u.Used = number(u.Measured)
		}
	}
	u.applyWithoutForecast()
	return u
}
func (u *Usage) applyWithoutForecast() {
	if c := u.Calibration; c != nil {
		u.Used = number(c.Bytes + max(0, u.Measured-c.Local))
	}
}

// Caller holds s.mu. Polling the mobile view must not rescan a month every five seconds.
func (s *server) liveUsage(n Node, now int64) (Usage, error) {
	end := now / 60 * 60
	if end != s.usageEnd || n.committed != s.usageCommit || s.usageEnd == 0 {
		u, e := usage(s.db, n.Name, s.cfg.Plans[n.Name], end)
		if e != nil {
			return Usage{}, e
		}
		s.usageCache, s.usageEnd, s.usageCommit = u, end, n.committed
	}
	var extra Values
	if n.pendingSince >= s.usageCache.From && n.At > now-21 {
		extra = n.pending
	}
	return s.usageCache.live(extra), nil
}
func (s *server) calibrate(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("node")
	var b struct {
		GB    *float64
		From  int64
		Clear bool
	}
	if id != s.cfg.Name || decode(http.MaxBytesReader(w, r.Body, 512), &b) != nil || (b.Clear == (b.GB != nil)) || (b.GB != nil && (*b.GB < 0 || *b.GB > 1e9)) {
		w.WriteHeader(400)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().Unix()
	n := s.nodes[id]
	u, e := s.liveUsage(n, now)
	if e != nil {
		w.WriteHeader(500)
		return
	}
	if u.From != b.From || (!b.Clear && (now-n.At > 20 || n.Live["tx"] == nil || n.Live["rx"] == nil)) {
		w.WriteHeader(409)
		return
	}
	if b.Clear {
		_, e = s.db.Exec("DELETE FROM calibration WHERE node=?", id)
	} else {
		c, _ := json.Marshal(Calibration{At: now, Bytes: *b.GB * 1e9, Local: u.Measured, Minutes: u.Minutes})
		_, e = s.db.Exec("INSERT OR REPLACE INTO calibration(node,start,mode,body) VALUES(?,?,?,?)", id, u.From, u.Mode, c)
	}
	if e != nil {
		w.WriteHeader(500)
		return
	}
	s.usageEnd = 0
	w.WriteHeader(204)
}
