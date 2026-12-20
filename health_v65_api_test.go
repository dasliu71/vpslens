package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestV65FullAPICommitsProgressAfterClientDisconnect(t *testing.T) {
	db, e := sql.Open("sqlite3", filepath.Join(t.TempDir(), "api.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e = schema(db); e != nil {
		t.Fatal(e)
	}
	key := strings.Repeat("k", 43)
	admin := "synthetic"
	if _, e = db.Exec("INSERT INTO sessions VALUES(?,?)", sum(admin+key), time.Now().Add(time.Hour).Unix()); e != nil {
		t.Fatal(e)
	}
	store := v65JobStore{db}
	if e = store.initialize(); e != nil {
		t.Fatal(e)
	}
	worker := &v65JobWorker{store: store}
	defer worker.shutdown(context.Background())
	progress := make(chan struct{})
	var stages [5]v65JobStage
	for i := range stages {
		stages[i] = v65JobStage{Run: func(_ context.Context, p v65JobProgress, _ v65SaveEvidence) error { return p(1, 1, 128) }}
	}
	stages[1] = v65JobStage{Run: func(ctx context.Context, p v65JobProgress, save v65SaveEvidence) error {
		if e := p(5, 18, 160); e != nil {
			return e
		}
		entry, e := v65SafeLatency(v65LatencyResult{ID: "fixture-private", Province: "JX", Carrier: "telecom", Attempts: []HealthSample{{MS: number(6)}}})
		if e != nil {
			return e
		}
		if e = save(entry); e != nil {
			return e
		}
		close(progress)
		<-ctx.Done()
		return ctx.Err()
	}}
	s := &server{db: db, control: control{admin: admin}}
	request := func(ctx context.Context, method, path, body string, auth bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("X-VPSLens", "1")
		if auth {
			req.AddCookie(&http.Cookie{Name: "vs_device", Value: key})
		}
		out := httptest.NewRecorder()
		s.handler().ServeHTTP(out, req)
		return out
	}
	bg := context.Background()
	const path = "/api/health/full"
	const id = "synthetic-api-123456"
	const start = `{"Action":"start","ID":"` + id + `","Confirm":true}`
	if out := request(bg, "GET", path, "", false); out.Code != 401 {
		t.Fatalf("anonymous progress status: %d", out.Code)
	}
	if out := request(bg, "POST", path, start, true); out.Code != 503 {
		t.Fatalf("not-configured start status: %d", out.Code)
	}
	s.fullHealth = &v65Panel{store: store, worker: worker, lifetime: bg, budget: v65TrialMax, checkReady: func() bool { return true }, prepare: func() ([5]v65JobStage, error) { return stages, nil }}
	if out := request(bg, "POST", path, `{"Action":"start","ID":"`+id+`","Confirm":true,"Destination":"anything"}`, true); out.Code != 400 {
		t.Fatalf("accepted unsupported request: %d", out.Code)
	}
	client, disconnect := context.WithCancel(bg)
	if out := request(client, "POST", path, start, true); out.Code != 200 {
		t.Fatalf("start: %d", out.Code)
	}
	disconnect()
	select {
	case <-progress:
	case <-time.After(time.Second):
		t.Fatal("client disconnect killed job")
	}
	out := request(bg, "GET", path+"?id="+id, "", true)
	var state v65PanelState
	if e = json.Unmarshal(out.Body.Bytes(), &state); out.Code != 200 || e != nil || state.Run == nil ||
		state.Run.State != "running" || state.Run.Done != 5 || state.Run.Bytes != 160 {
		t.Fatalf("reopen got %d, %s, %v", out.Code, out.Body.String(), e)
	}
	report := request(bg, "GET", path+"?report=1&id="+id, "", true)
	if report.Code != 200 || json.Unmarshal(report.Body.Bytes(), &state) != nil || len(state.Evidence) != 1 || strings.Contains(report.Body.String(), "fixture-private") {
		t.Fatalf("evidence not safe on reread: %d, %s", report.Code, report.Body.String())
	}
	if out := request(bg, "POST", path, `{"Action":"cancel","ID":"`+id+`"}`, true); out.Code != 202 {
		t.Fatalf("cancel: %d", out.Code)
	}

	// The same authenticated phone can start another manual check after cancellation.
	worker.mu.Lock()
	done := worker.done
	worker.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("cancel timeout")
		}
	}
	worker.manual = v65ManualBudget{1000, 2000}
	stages[1].Run = stages[0].Run
	for _, next := range []string{"synthetic-second-01", "synthetic-third-002"} {
		body := strings.Replace(start, id, next, 1)
		if res := request(bg, "POST", path, body, true); res.Code != 200 {
			t.Fatalf("repeat: %d", res.Code)
		}
		worker.mu.Lock()
		ch := worker.done
		worker.mu.Unlock()
		if ch != nil {
			select {
			case <-ch:
			case <-time.After(2 * time.Second):
				t.Fatal("job timeout")
			}
		}
		readback := request(bg, "GET", path+"?report=1&id="+next, "", true)
		var st v65PanelState
		if json.Unmarshal(readback.Body.Bytes(), &st) != nil || st.Run == nil || st.Run.ID != next || st.Run.State != "complete" || !st.Ready {
			t.Fatalf("repeat lost: %v", readback.Code)
		}
		if again := request(bg, "POST", path, body, true); again.Code != 200 {
			t.Fatal("idempotent rerun")
		}
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM health_full_reservations").Scan(&count); err != nil || count != 2 {
		t.Fatalf("duplicate runs: %d", count)
	}
}
