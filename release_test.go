package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAccessLifecycle(t *testing.T) {
	db := testDB(t)
	s := newServer(db, Config{Name: "A"})
	root := t.TempDir()
	path := filepath.Join(root, "login")
	k, e := keyFile(path)
	if e != nil || len(k) != 43 {
		t.Fatal(e)
	}
	s.admin = k
	st, _ := os.Stat(path)
	if st.Mode().Perm() != 0600 {
		t.Fatal(st.Mode())
	}
	run := func(r *http.Request, code int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		if w.Code != code {
			t.Fatal(r.URL, code, w.Code)
		}
		return w
	}
	for _, p := range []string{"live", "overview", "routes", "speeds", "events", "compare", "history"} {
		run(httptest.NewRequest("GET", "http://localhost/api/"+p, nil), 401)
	}
	run(httptest.NewRequest("POST", "http://localhost/api/login", nil), 403)
	r := authenticated(t, s, "http://localhost/api/live")
	run(r, 200)
	c, _ := r.Cookie("vs_device")
	if c == nil || strings.Contains(c.Value, k) {
		t.Fatal("bad cookie")
	}
	var ttl int64
	if e := db.QueryRow("select expires from sessions").Scan(&ttl); e != nil || ttl-time.Now().Unix() < 30*day-10 {
		t.Fatal("expiry", e)
	}
	out := httptest.NewRequest("POST", "http://localhost/api/logout", nil)
	out.AddCookie(c)
	out.Header.Set("X-VPSLens", "1")
	run(out, 204)
	run(r, 401)
	for i := 0; i < 9; i++ {
		req := httptest.NewRequest("POST", "http://localhost/api/login", strings.NewReader("{}"))
		req.Header.Set("X-VPSLens", "1")
		if i < 8 {
			run(req, 401)
		} else {
			run(req, 429)
		}
	}
}
func TestTicketGuard(t *testing.T) {
	key := randomID()
	ts := time.Now().Unix()
	c := Config{Name: "A", Options: Options{HourlyMiB: 1, PanelOrigin: "https://example.invalid"}}
	m := meter{}
	send := func(raw string, n string, body int, code int) int {
		t.Helper()
		r := httptest.NewRequest("POST", "http://localhost/measure?bytes="+n, bytes.NewReader(make([]byte, body)))
		w := httptest.NewRecorder()
		r.Header.Set("Origin", c.PanelOrigin)
		r.Header.Set("X-Measure", raw)
		m.serve(w, r, key, c)
		if w.Code != code || w.Header().Get("Access-Control-Allow-Origin") != c.PanelOrigin {
			t.Fatal(code, w.Code)
		}
		return w.Body.Len()
	}
	send(ticket(key, "B", ts+100), "0", 0, 401)
	send(ticket(key, "A", ts-1), "0", 0, 401)
	tok := ticket(key, "A", ts+100)
	send(tok, "-1", 0, 400)
	send(tok, "100000000", 0, 400)
	send(tok, "0", 1024, 204)
	if send(tok, "65536", 0, 200) != 65536 {
		t.Fatal("size")
	}
	send(tok, "1048576", 0, 429)
}
func TestReturnRules(t *testing.T) {
	for addr, as := range map[string]uint32{"1.71.103.12": 4809, "1.28.41.11": 9929, "223.118.32.10": 58807, "1.48.0.1": 4134, "127.0.0.1": 0} {
		if n := lookup(netip.MustParseAddr(addr)); n != as {
			t.Fatal(addr, n)
		}
	}
	c := Config{Name: "n", Options: Options{Returns: map[string]string{"x": "127.0.0.1"}}}
	if c.validate() == nil {
		t.Fatal("loopback allowed")
	}
	db := testDB(t)
	s := newServer(db, c)
	for i := 0; i < 6; i++ {
		ip := "1.71.103.111"
		if i >= 3 {
			ip = "1.28.41.11"
		}
		r := Trace{Label: "test", Family: "IPv4", At: int64(100 + i), Reached: true, Hops: []Hop{{TTL: 1, Address: ip, MS: number(1)}, {TTL: 2, Address: "1.48.0.112", MS: number(2)}}}
		if e := s.saveTrace("n", r); e != nil {
			t.Fatal(e)
		}
	}
	var count int
	if e := db.QueryRow("SELECT count(*) FROM events WHERE label LIKE '%回程变化%'").Scan(&count); e != nil || count != 1 {
		t.Fatal(e, count)
	}
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, authenticated(t, s, "http://localhost/api/routes?node=n"))
	if w.Code != 200 || strings.Contains(w.Body.String(), "1.71.103.111") || !strings.Contains(w.Body.String(), "电信 CN2") {
		t.Fatal("mask or path")
	}
}
func TestLocalTrace(t *testing.T) {
	// Only loopback in this integration check. Never use a public target.
	for _, a := range []string{"127.0.0.1", "::1"} {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		x := trace(ctx, "loopback", netip.MustParseAddr(a))
		cancel()
		if !x.Reached {
			if a == "::1" && x.Error != "" {
				t.Log("IPv6 not available")
				continue
			}
			t.Fatalf("%+v", x)
		}
		t.Log("return path", x.Family, len(x.Hops), "hop")
	}
}
func TestLocalICMP(t *testing.T) {
	v, e := echo(netip.MustParseAddr("127.0.0.1"))
	if e != nil {
		t.Skipf("Linux ping socket unavailable: %v", e)
	}
	if v == nil {
		t.Fatal("no response")
	}
}
func TestCompareAndRecovery(t *testing.T) {
	db := testDB(t)
	end := time.Date(2026, 12, 20, 16, 0, 0, 0, time.UTC).Unix()
	for hr := 0; hr < 24; hr++ {
		if e := save(db, "node", end-int64(hr)*3600, Values{"icmp/test": number(float64(hr))}); e != nil {
			t.Fatal(e)
		}
	}
	v, e := compare(db, "node", "icmp/test", end, 1, true)
	if e != nil || v.N != 3 || *v.Median != 3 || *v.P95 != 4 {
		t.Fatal(e, v)
	}
	for i := 0; i < 3; i++ {
		if e = transition(db, "node", map[string]bool{"CPU": i < 2}, end+int64(i)); e != nil {
			t.Fatal(e)
		}
	}
	var stop int64
	if e = db.QueryRow("select stop from events").Scan(&stop); e != nil || stop != end+2 {
		t.Fatal(e, stop)
	}
}
func TestRenewAndAgent(t *testing.T) {
	p := Plan{ExpiresOn: "2025-01-31", AutoRenew: true}
	x := p.window(time.Date(2026, 2, 27, 1, 0, 0, 0, time.UTC).Unix())
	if *x.ExpiryDays != 1 {
		t.Fatal("month clamp")
	}
	r := Report{At: 100, Live: Values{"cpu": number(1)}, Unavailable: []string{"icmp/线路"}}
	if !validateReport(r, 100) {
		t.Fatal("unavailable ICMP")
	}
	r.Trace = &Trace{At: 100, Label: "bad", Family: "IPv4", Hops: []Hop{{TTL: 1, Address: "bad"}}}
	if validateReport(r, 100) {
		t.Fatal("invalid hop")
	}
}

func TestPanelOriginAndProbeIdentity(t *testing.T) {
	c := Config{Name: "Local", Options: Options{PanelOrigin: "https://panel.example.invalid"}, Targets: map[string]string{"本机 443": "127.0.0.1:443"}}
	if e := c.validate(); e != nil {
		t.Fatal(e)
	}
	info := hostInfo(c)
	if !info.valid() || info.Targets["tcp/本机 443"] != sum("tcp/127.0.0.1:443") {
		t.Fatal("target match")
	}
	s := newServer(testDB(t), c)
	s.admin = randomID()
	for _, host := range []string{"https://panel.example.invalid", "https://unrelated.invalid"} {
		r := httptest.NewRequest("POST", host+"/api/login", strings.NewReader(`{"Key":"`+s.admin+`","Remember":true}`))
		r.TLS = nil
		r.Header.Set("X-VPSLens", "1")
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		if host != c.PanelOrigin {
			if w.Code != 403 {
				t.Fatal(w.Code)
			}
			continue
		}
		cookies := w.Result().Cookies()
		if w.Code != 204 || len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
			t.Fatal("proxy session cookie")
		}
	}
}
