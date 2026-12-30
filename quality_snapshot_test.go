package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestQualitySnapshotBoundaries(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "snapshot.json")
	s := &server{cfg: Config{QualitySnapshot: p}}
	req := httptest.NewRequest(http.MethodGet, "http://localhost/api/quality-snapshot", nil)
	rr := httptest.NewRecorder()
	s.handler().ServeHTTP(rr, req)
	if rr.Code != 401 {
		t.Fatalf("unauthenticated %d", rr.Code)
	}
	rr = httptest.NewRecorder()
	s.qualitySnapshotAPI(rr, req)
	if rr.Code != 503 {
		t.Fatalf("missing %d", rr.Code)
	}
	if err := os.WriteFile(p, []byte(`{"schema":2,"at":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	rr = httptest.NewRecorder()
	s.qualitySnapshotAPI(rr, req)
	if rr.Code != 503 {
		t.Fatalf("invalid %d", rr.Code)
	}
	if err := os.WriteFile(p, []byte(`{"schema":1,"at":1,"series":[],"routes":[],"external":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	rr = httptest.NewRecorder()
	s.qualitySnapshotAPI(rr, req)
	if rr.Code != 200 {
		t.Fatalf("valid %d", rr.Code)
	}
}
