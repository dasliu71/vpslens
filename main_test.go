package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	db, e := openDB(filepath.Join(t.TempDir(), "test.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	return db
}
func TestHistory(t *testing.T) {
	db := testDB(t)
	now := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC).Unix()
	for i := 0; i < 100; i++ {
		if e := save(db, "a", now-int64(i)*60, Values{"tcp/x": number(float64(i + 1)), "rxBytes": number(23)}); e != nil {
			t.Fatal(e)
		}
	}
	for _, s := range []struct {
		ts int64
		v  *float64
	}{{now, number(9999)}, {now - 36000, nil}, {now - 7*day, number(1000)}, {now - 30*day, number(2000)}} {
		if err := save(db, "a", s.ts, Values{"tcp/x": s.v}); err != nil {
			t.Fatal(err)
		}
	}
	h, e := history(db, "a", "tcp/x", "1h", now)
	if e != nil {
		t.Fatal(e)
	}
	if h.Week.N != 100 || h.Week.Attempts != 101 || *h.Week.P95 != 95 || h.Month.N != 101 || *h.Month.P95 != 96 || len(h.Points) != 60 || *h.Traffic["rxBytes"] != 2300 {
		t.Fatalf("%+v", h)
	}
	for _, r := range []string{"24h", "7d", "30d", "1y"} {
		h, e = history(db, "a", "tcp/x", r, now)
		if e != nil || len(h.Points) == 0 {
			t.Fatal(r, e)
		}
	}
	if *h.Points[len(h.Points)-1].V != 50.5 {
		t.Fatal("daily average includes missing or duplicate samples")
	}
	h, e = history(db, "b", "tcp/x", "7d", now)
	if e != nil || h.Month.P95 != nil || h.Traffic["rxBytes"] != nil {
		t.Fatal("empty series")
	}
}
func TestExpiry(t *testing.T) {
	db := testDB(t)
	now := time.Now().UTC().Truncate(time.Hour)
	for _, at := range []time.Time{now, now.Add(-90 * 24 * time.Hour), now.Add(-91 * 24 * time.Hour), now.AddDate(-2, 0, 0), now.AddDate(-3, 0, 0)} {
		if err := save(db, "a", at.Unix(), Values{"cpu": number(5)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := expire(db, now); err != nil {
		t.Fatal(err)
	}
	for span, want := range map[int]int{60: 2, 3600: 4, 86400: 5} {
		var n int
		if e := db.QueryRow("SELECT count(*) FROM samples WHERE span=?", span).Scan(&n); e != nil || n != want {
			t.Fatal(span, n, e)
		}
	}
}
func TestCounters(t *testing.T) {
	t0 := time.Now()
	a := counters{at: t0, total: 100, idle: 75, rx: 200, tx: 895, network: true}
	b := counters{at: t0.Add(time.Minute), total: 200, idle: 155, rx: 800, tx: 900, network: true}
	m := metrics(a, b, true)
	if *m["cpu"] < 19.999 || *m["cpu"] > 20.001 || *m["rx"] != 10 || *m["txBytes"] != 5 {
		t.Fatal(m)
	}
	b.rx = 0
	if metrics(a, b, true)["rx"] != nil {
		t.Fatal("reset counter")
	}
	b.at = t0.Add(3 * time.Minute)
	if metrics(a, b, true)["cpu"] != nil {
		t.Fatal("gap")
	}
}
func TestAgent(t *testing.T) {
	db := testDB(t)
	key := strings.Repeat("a", 48)
	id := "从机 1"
	s := newServer(db, Config{Name: "local", Agents: map[string]string{id: key}})
	h := s.handler()
	ts := time.Now().Unix()
	rep := Report{At: ts, Live: Values{"cpu": number(24)}, Probes: Values{"tcp/本机": nil}}
	call := func(host, key string, r Report, want int) {
		t.Helper()
		b, _ := json.Marshal(r)
		req := httptest.NewRequest("POST", "http://"+host+"/api/report", bytes.NewReader(b))
		w := httptest.NewRecorder()
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("X-Node", url.PathEscape(id))
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatal(w.Code, want)
		}
	}
	call("example.com", key, rep, 403)
	call("localhost", "x", rep, 401)
	call("127.0.0.1", key, rep, 204)
	call("localhost", key, rep, 409)
	rep.At = ts - 90
	call("localhost", key, rep, 400)
	rep.At = ts + 1
	rep.Live["cpu"] = number(150)
	call("localhost", key, rep, 400)
	if !s.list(ts)[1].Online || s.list(ts + 21)[1].Online {
		t.Fatal("stale node")
	}
	for _, route := range []string{"/api/live", "/api/history?metric=cpu&range=1h&node=local", "/"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, authenticated(t, s, "http://localhost"+route))
		if w.Code != 200 || strings.Contains(w.Body.String(), key) {
			t.Fatal(route, w.Code)
		}
	}
}
func TestProbeAndBusyPort(t *testing.T) {
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	addr := ln.Addr().String()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if probe(ctx, map[string]string{"ok": addr})["tcp/ok"] == nil {
		t.Fatal("expected open socket")
	}
	if e := run(ctx, Config{Name: "test"}, ":memory:", ln.Addr().(*net.TCPAddr).Port); e == nil {
		t.Fatal("busy port")
	}
	ln.Close()
	if probe(ctx, map[string]string{"closed": addr})["tcp/closed"] != nil {
		t.Fatal("expected closed socket")
	}
}
func TestConfig(t *testing.T) {
	var c Config
	if decode(bytes.NewReader(initial), &c) != nil || c.validate() != nil {
		t.Fatal("bad template")
	}
	c.Endpoint = "http://example.com/api/report"
	c.Token = strings.Repeat("a", 32)
	if c.validate() == nil {
		t.Fatal("accepted http")
	}
	c.Endpoint = "https://example.com/api/report"
	if e := c.validate(); e != nil {
		t.Fatal(e)
	}
	c.Endpoint = ""
	c.Token = ""
	c.Agents = map[string]string{"a": strings.Repeat("x", 32), "b": strings.Repeat("x", 32)}
	if c.validate() == nil {
		t.Fatal("accepted duplicate keys")
	}
}
func TestLongRun(t *testing.T) {
	if os.Getenv("LONG_TEST") == "" {
		t.Skip("set LONG_TEST=1 to simulate 45 days")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "test.db")
	db, e := openDB(path)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	now := time.Now().Unix() / 60 * 60
	for i := 64799; i >= 0; i-- {
		v := number(float64(i % 100))
		m := Values{"cpu": v, "mem": number(38.2), "disk": number(11.9), "rx": number(200.1), "tx": number(733.57), "rxBytes": number(12006), "txBytes": number(44014), "tcp/本机 443": number(.145)}
		if e := save(db, "Local", now-int64(i)*60, m); e != nil {
			t.Fatal(e)
		}
	}
	start := time.Now()
	h, e := history(db, "Local", "cpu", "30d", now)
	if e != nil || h.Month.N != 43200 || h.Week.N != 10080 || *h.Month.P95 != 94 || *h.Week.P95 != 94 {
		t.Fatal(e, h.Week, h.Month)
	}
	dur := time.Since(start)
	var rows int
	db.QueryRow("SELECT COUNT(*) FROM samples").Scan(&rows)
	db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	st, e := os.Stat(path)
	if e != nil {
		t.Fatal(e)
	}
	fmt.Printf("45d / 8 series / rows=%d / database=%d bytes / query=%s / 7d=%d / 30d=%d / P95=%.0f\n", rows, st.Size(), dur, h.Week.N, h.Month.N, *h.Month.P95)
}

func TestTLSAgentRoundTrip(t *testing.T) {
	key := strings.Repeat("5", 64)
	db := testDB(t)
	s := newServer(db, Config{Name: "primary", Agents: map[string]string{"节点 B": key}})
	ts := httptest.NewTLSServer(s.handler())
	defer ts.Close()
	config := Config{Name: "节点 B", Endpoint: ts.URL + "/api/report", Token: key}
	if e := config.validate(); e != nil {
		t.Fatal(e)
	}
	send := sender(context.Background(), config, ts.Client().Transport)
	now := time.Now().Unix()
	if e := send(Report{At: now, Live: Values{"cpu": number(28.8)}, Minute: Values{"cpu": number(15.6)}, Probes: Values{"tcp/端口": number(0.26)}}); e != nil {
		t.Fatal(e)
	}
	h, e := history(db, "节点 B", "cpu", "24h", now)
	if e != nil || h.Week.N != 1 || *h.Week.P95 != 15.6 || *s.list(now)[1].Live["cpu"] != 28.8 {
		t.Fatal("report mismatch", e)
	}
}
func authenticated(t *testing.T, s *server, uri string) *http.Request {
	t.Helper()
	if s.admin == "" {
		s.admin = randomID()
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "http://localhost/api/login", strings.NewReader(`{"Key":"`+s.admin+`","Remember":true}`))
	r.Header.Set("X-VPSLens", "1")
	s.handler().ServeHTTP(w, r)
	if w.Code != 204 {
		t.Fatal("login", w.Code)
	}
	req := httptest.NewRequest("GET", uri, nil)
	req.AddCookie(w.Result().Cookies()[0])
	return req
}
