package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHealthAuthAndIdempotence(t *testing.T) {
	s := newServer(testDB(t), Config{Name: "fixture"})
	s.health.ctx = context.Background()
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
