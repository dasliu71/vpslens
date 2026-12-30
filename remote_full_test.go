package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFullRemoteRoundTrip(t *testing.T) {
	db, e := openDB(filepath.Join(t.TempDir(), "hub.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	key, admin := randomID(), randomID()
	if _, e = db.Exec("INSERT INTO sessions VALUES(?,?)", sum(admin+key), time.Now().Add(time.Hour).Unix()); e != nil {
		t.Fatal(e)
	}
	token := randomID()
	s := &server{db: db, cfg: Config{Name: "hub", Agents: map[string]string{"A": token, "B": randomID()}}, control: control{admin: admin}}
	hub := httptest.NewTLSServer(s.handler())
	defer hub.Close()
	adb, e := openDB(filepath.Join(t.TempDir(), "agent.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer adb.Close()
	st := v65JobStore{adb}
	if e = st.initialize(); e != nil {
		t.Fatal(e)
	}
	worker := &v65JobWorker{store: st}
	defer worker.shutdown(context.Background())
	var count atomic.Int32
	seen := make(chan struct{}, 2)
	var stages [3]v65JobStage
	for i := range stages {
		stages[i] = v65JobStage{Run: func(_ context.Context, p v65JobProgress, _ v65SaveEvidence) error { return p(1, 1, uint64(64+i*100)) }}
	}
	stages[1].Run = func(ctx context.Context, p v65JobProgress, save v65SaveEvidence) error {
		if e := p(3, 18, 160); e != nil {
			return e
		}
		entry, e := v65SafeLatency(v65LatencyResult{ID: "fixture-private", Province: "JX", Carrier: "telecom", Attempts: []HealthSample{{MS: number(5)}}})
		if e != nil {
			return e
		}
		if e = save(entry); e != nil {
			return e
		}
		if count.Add(1) == 1 {
			seen <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		}
		return p(18, 18, 200)
	}
	ctx, cancel := context.WithCancel(context.Background())
	panel := &v65Panel{store: st, worker: worker, lifetime: ctx, budget: v65TrialMax, checkReady: func() bool { return true }, prepare: func() ([3]v65JobStage, error) { return stages, nil }}
	done := make(chan struct{})
	go func() {
		defer close(done)
		fullClientLoop(ctx, Config{Name: "A", Token: token, Endpoint: hub.URL + "/api/report"}, panel, hub.Client())
	}()
	defer func() { cancel(); <-done }()
	call := func(method, path, b string, auth bool, want int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, "http://localhost/api/"+path, strings.NewReader(b))
		req.Header.Set("X-VPSLens", "1")
		if auth {
			req.AddCookie(&http.Cookie{Name: "vs_device", Value: key})
		}
		out := httptest.NewRecorder()
		s.handler().ServeHTTP(out, req)
		if out.Code != want {
			t.Fatalf("%s status %d want %d", path, out.Code, want)
		}
		return out.Body.Bytes()
	}
	const path = "remote-full?node=A"
	id := randomID()
	start := func(id string) string { return `{"Action":"start","Confirm":true,"ID":"` + id + `"}` }
	call("GET", path, "", false, 401)
	call("POST", "full-agent", "{}", false, 401)
	call("GET", path+"&node=B", "", true, 404)
	call("GET", path+"&url=bad", "", true, 400)
	call("POST", path, `{"Action":"start","ID":"`+id+`"}`, true, 400)
	call("POST", path, start(id), true, 200)
	select {
	case <-seen:
	case <-time.After(2 * time.Second):
		t.Fatal("no progress")
	}
	call("POST", path, start(id), true, 200)
	read := func() v65PanelState {
		var v v65PanelState
		data := call("GET", path, "", true, 200)
		if json.Unmarshal(data, &v) != nil || v.Run == nil {
			t.Fatal("missing state")
		}
		return v
	}
	if r := read(); r.Run.Done != 3 || r.Run.ID != id || r.Run.State != "running" {
		t.Fatal("progress mismatch")
	}
	call("POST", path, `{"Action":"cancel","ID":"`+id+`"}`, true, 202)
	for i := 0; i < 50 && read().Run.State == "running"; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if read().Run.State != "cancelled" {
		t.Fatal("cancel failed")
	}
	report := call("GET", path+"&id="+id+"&report=1&compare=1&peak=0", "", true, 200)
	var result v65PanelState
	if json.Unmarshal(report, &result) != nil || len(result.Evidence) != 1 || bytes.Contains(report, []byte("fixture-private")) {
		t.Fatal("evidence missing or leaked")
	}
	next := randomID()
	call("POST", path, start(next), true, 200)
	for i := 0; i < 50 && read().Run.State == "running"; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if read().Run.State != "complete" || count.Load() != 2 {
		t.Fatal("duplicate or incomplete")
	}
	for _, days := range []string{"7", "30"} {
		h := call("GET", path+"&history=1&peak=0&days="+days, "", true, 200)
		if !bytes.Contains(h, []byte(next)) {
			t.Fatal("history not found")
		}
	}
	if bytes.Contains(call("GET", "health/full", "", true, 200), []byte(next)) {
		t.Fatal("history mixed")
	}
}
func TestFullRemoteBoundaries(t *testing.T) {
	s := &server{cfg: Config{Agents: map[string]string{"A": randomID(), "B": randomID()}}}
	id := randomID()
	box := s.fullBox("A")
	box.pending[id] = make(chan fullAnswer, 1)
	for _, test := range []struct {
		name, token string
		want        int
	}{{"A", s.cfg.Agents["B"], 401}, {"B", s.cfg.Agents["B"], 410}, {"A", s.cfg.Agents["A"], 204}, {"A", s.cfg.Agents["A"], 410}} {
		b, _ := json.Marshal(fullAnswer{Ticket: id, Status: 200, Data: json.RawMessage("{}")})
		r := httptest.NewRequest("POST", "http://localhost/api/full-agent", bytes.NewReader(b))
		r.Header.Set("X-Node", test.name)
		r.Header.Set("Authorization", "Bearer "+test.token)
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		if w.Code != test.want {
			t.Fatal(w.Code)
		}
	}
	for _, op := range []fullOp{{Ticket: id, Node: "A", Expires: time.Now().Unix() - 1, Method: "GET"}, {Ticket: id, Node: "B", Expires: time.Now().Unix() + 5, Method: "GET"}, {Ticket: id, Node: "A", Expires: time.Now().Unix() + 5, Method: "POST", Body: json.RawMessage(`{"Action":"start","ID":"1234567890abcdef","Confirm":true,"Address":"localhost"}`)}} {
		if handleFullOp(nil, "A", op).Status != 400 {
			t.Fatal("accepted invalid task")
		}
	}
}

func TestFullRemoteOfflineAndOrigin(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	key, admin := randomID(), randomID()
	if _, err = db.Exec("INSERT INTO sessions VALUES(?,?)", sum(admin+key), time.Now().Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	s := &server{db: db, cfg: Config{Name: "hub", Options: Options{PanelOrigin: "https://panel.example"}, Agents: map[string]string{"A": randomID()}}, control: control{admin: admin}}
	req := httptest.NewRequest("POST", "https://panel.example/api/remote-full?node=A", strings.NewReader(`{"Action":"start","Confirm":true,"ID":"0123456789abcdef"}`))
	req.AddCookie(&http.Cookie{Name: "vs_device", Value: key})
	req.Header.Set("X-VPSLens", "1")
	req.Header.Set("Origin", "https://wrong.example")
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-origin write: %d", w.Code)
	}
	q := httptest.NewRequest("GET", "https://panel.example/api/remote-full?node=A", nil)
	q.AddCookie(&http.Cookie{Name: "vs_device", Value: key})
	w = httptest.NewRecorder()
	s.handler().ServeHTTP(w, q)
	if w.Code != http.StatusServiceUnavailable || w.Body.Len() != 0 {
		t.Fatalf("offline agent must not return a hub report: %d", w.Code)
	}
	if len(s.fullBox("A").pending) != 0 {
		t.Fatal("offline request left a pending ticket")
	}
}
