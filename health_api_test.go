package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHealthAuthAndIdempotence(t *testing.T) {
	s := newServer(testDB(t), Config{Name: "fixture"})
	s.health.ctx = context.Background()
	s.health.routeClock = func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
	s.admin = strings.Repeat("a", 40)
	h := s.handler()
	req := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
		r.Header.Set("X-VPSLens", "1")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	path := "/api/health?node=fixture"
	start := `{"Action":"start","Mode":"national","Family":"IPv4","Protocol":"tcp","Token":"test-start-t-0001"}`
	if w := req("POST", path, start, nil); w.Code != 401 {
		t.Fatal(w.Code)
	}
	auth := req("POST", "/api/login", fmt.Sprintf(`{"Key":%q}`, s.admin), nil)
	if auth.Code != 204 {
		t.Fatal(auth.Code)
	}
	cookie := auth.Result().Cookies()[0]
	if w := req("POST", "/api/health?node=other", start, cookie); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := req("POST", path, start, cookie); w.Code != 422 {
		t.Fatal(w.Code)
	}
	s.cfg.Returns = map[string]string{"test": "192.0.2.1"}
	start = strings.Replace(start, "national", "common", 1)
	var original string
	for i := 0; i < 2; i++ {
		w := req("POST", path, start, cookie)
		var r HealthRun
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &r) != nil || r.ID == "" || r.Configured != 0 {
			t.Fatal(w.Code, w.Body.String())
		}
		if i == 0 {
			original = r.ID
		} else if original != r.ID {
			t.Fatal("duplicate run")
		}
	}
	s.health.wait.Wait()
	w := req("POST", path, fmt.Sprintf(`{"Action":"delete","ID":%q}`, original), cookie)
	if w.Code != 204 {
		t.Fatal(w.Code)
	}
	start = strings.Replace(start, "0001", "0002", 1)
	if w = req("POST", path, start, cookie); w.Code != 429 {
		t.Fatal(w.Code)
	}
	if w = req("GET", path, cookie.Value, cookie); w.Code != 200 || w.Body.String() != "[]\n" {
		t.Fatal(w.Code, w.Body.String())
	}
	var n int
	if s.db.QueryRow("SELECT count(*) FROM health_cooldown WHERE stamp<=?", time.Now().Unix()).Scan(&n) != nil || n != 1 {
		t.Fatal(n)
	}
}

func TestHealthIsolatedMeasurementPipeline(t *testing.T) {
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer ln.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cat := HealthCatalog{Version: "fixture", Targets: []HealthTarget{{
		ID: "controlled", Alias: "synthetic", Province: "JX", Carrier: "telecom",
		Address: "59.43.1.7", Port: 443, Protocol: "tcp", Family: "IPv4", Source: "synthetic-only",
		VerifiedAt: "2026-01-01T00:00:00Z",
	}}}
	s := newServer(testDB(t), Config{Name: "fixture", HealthCatalog: &cat})
	s.health.ctx = ctx
	s.admin = strings.Repeat("k", 40)
	dial := net.Dialer{}
	s.health.measurement = &healthBatch{measure: func(ctx context.Context, tgt HealthTarget) HealthSample {
		if tgt.ID != "controlled" {
			return HealthSample{Failure: "unapproved"}
		}
		return measureHealthTCP(ctx, ln.Addr().(*net.TCPAddr).AddrPort(), dial.DialContext)
	}}
	handler := s.handler()
	login := httptest.NewRequest("POST", "http://localhost/api/login", strings.NewReader(fmt.Sprintf(`{"Key":%q}`, s.admin)))
	login.Header.Set("X-VPSLens", "1")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, login)
	if w.Code != 204 {
		t.Fatal(w.Code)
	}
	cookie := w.Result().Cookies()[0]
	url := "http://localhost/api/health?node=fixture"
	start := httptest.NewRequest("POST", url, strings.NewReader(`{"Action":"start","Mode":"national","Family":"IPv4","Protocol":"tcp","Token":"fixture-run-0002","Routes":"skip"}`))
	start.Header.Set("X-VPSLens", "1")
	start.AddCookie(cookie)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, start)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	s.health.wait.Wait()
	get := httptest.NewRequest("GET", url, nil)
	get.AddCookie(cookie)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, get)
	var runs []HealthRun
	if json.Unmarshal(w.Body.Bytes(), &runs) != nil || len(runs) != 1 || runs[0].State != "complete" || len(runs[0].Results) != 1 ||
		runs[0].Results[0].Median == nil || len(runs[0].Results[0].Attempts) != 5 {
		t.Fatal(w.Body.String())
	}
	if strings.Contains(w.Body.String(), cat.Targets[0].Address) {
		t.Fatal("report disclosed endpoint address")
	}
}
