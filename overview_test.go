package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRolling24Hours(t *testing.T) {
	db := testDB(t)
	end := time.Date(2026, 12, 20, 0, 13, 0, 0, time.UTC).Unix()
	k := "tcp/测试"
	id := "node"
	for i := 0; i <= 1440; i++ {
		v := number(float64(i))
		if i == 1440 {
			v = number(999999)
		}
		if err := save(db, id, end-60*int64(i), Values{k: v}); err != nil {
			t.Fatal(err)
		}
	}
	m, e := mini(db, id, k, end)
	if e != nil || m.Attempts != 1440 || *m.Values[0] != 1432 || *m.Values[95] != 7 {
		t.Fatal(e, m)
	}
	h, e := history(db, id, k, "24h", end+51)
	if e != nil || len(h.Points) != 288 || h.Points[287].T != end || *h.Points[287].V != 2 || *h.Points[0].V != 1437 || h.Probe.Attempts != 1440 || *h.Probe.Mean != 719.5 || *h.Probe.Maximum != 1439 || *h.Probe.Jitter != 1 {
		t.Fatal("24h alignment", e, h.Probe)
	}
}
func TestMiniGaps(t *testing.T) {
	db := testDB(t)
	end := time.Now().Unix() / 60 * 60
	for i, v := range map[int]*float64{0: nil, 1: nil, 2: nil, 4: nil, 5: number(20), 6: number(10), 20: nil, 60: number(5)} {
		if e := save(db, "n", end-int64(i)*60, Values{"tcp/p": v}); e != nil {
			t.Fatal(e)
		}
	}
	m, e := mini(db, "n", "tcp/p", end)
	if e != nil || m.Streak != 3 || m.Failed != 5 || m.Failures[95] != 4 || m.Values[94] != nil || m.Values[93] != nil || *m.Values[95] != 15 {
		t.Fatal(m, e)
	}
	h, e := history(db, "n", "tcp/p", "24h", end)
	if e != nil || h.Probe.Failed != 5 || *h.Probe.Jitter != 10 {
		t.Fatal(h.Probe, e)
	}
}
func TestBilling(t *testing.T) {
	p := Plan{ResetDay: 31, LimitGB: 500, ExpiresOn: "2028-03-01"}
	now := time.Date(2028, 2, 29, 0, 0, 0, 0, time.FixedZone("test", 28800)).Unix()
	u := p.window(now)
	if u.From != now || u.Until-now != 31*day || *u.ExpiryDays != 1 || p.window(now-60).Until != now {
		t.Fatal(u)
	}
	db := testDB(t)
	for i := 0; i <= 1440; i++ {
		if err := save(db, "n", now+int64(i)*60, Values{"txBytes": number(300), "rxBytes": number(100)}); err != nil {
			t.Fatal(err)
		}
	}
	v, e := usage(db, "n", p, now+day)
	if e != nil || v.Minutes != 1440 || *v.Used != 576000 || *v.Forecast != 31*576000 {
		t.Fatal(v, e)
	}
	p.Mode = "tx"
	v, e = usage(db, "n", p, now+day)
	if e != nil || *v.Used != 432000 {
		t.Fatal(v, e)
	}
	v, e = usage(db, "n", Plan{}, now+2*day)
	if e != nil || v.Forecast != nil || v.Limit != 0 || v.ExpiryDays != nil {
		t.Fatal(v, e)
	}
	if (Plan{ResetDay: 32}).validate() == nil {
		t.Fatal("invalid reset day")
	}
}
func TestHomeAPI(t *testing.T) {
	db := testDB(t)
	key := strings.Repeat("Z", 36)
	s := newServer(db, Config{Name: "m", Agents: map[string]string{"a": key}})
	r := Report{At: time.Now().Unix(), Live: Values{"cpu": number(21)}, Probes: Values{"tcp/line": number(18)}, Uptime: 999}
	if e := s.accept("m", r); e != nil {
		t.Fatal(e)
	}
	for id, code := range map[string]int{"m": 200, "a": 200, "bad": 400} {
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, authenticated(t, s, "http://localhost/api/overview?node="+id))
		body := w.Body.String()
		if w.Code != code || strings.Contains(body, key) || strings.Contains(body, "tcp/line") != (id == "m") {
			t.Fatal(id, w.Code)
		}
	}
}
