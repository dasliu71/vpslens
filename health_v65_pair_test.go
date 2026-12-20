package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func v65PairFixture(t *testing.T, name string) *v65JobWorker {
	t.Helper()
	db, e := sql.Open("sqlite3", filepath.Join(t.TempDir(), name+".db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = db.Close() })
	s := v65JobStore{db}
	if e = s.initialize(); e != nil {
		t.Fatal(e)
	}
	w := &v65JobWorker{store: s, fingerprint: v65PlanFingerprint("JX", v65SixRegionFixture(), []string{"tcp-v65"}), receipt: "fixture-receipt-" + name, measurementScope: "fixture-scope-" + name}
	t.Cleanup(func() { c, x := context.WithTimeout(context.Background(), 2*time.Second); defer x(); _ = w.shutdown(c) })
	return w
}

func v65PairFixtureStages(delta float64, bytes uint64, started *atomic.Int32) [5]v65JobStage {
	var stages [5]v65JobStage
	for i := range stages {
		stages[i].Run = func(_ context.Context, p v65JobProgress, _ v65SaveEvidence) error {
			if i == 0 {
				started.Add(1)
			}
			return p(1, 1, bytes)
		}
	}
	stages[1].Run = func(_ context.Context, p v65JobProgress, save v65SaveEvidence) error {
		for i, slot := range v65SixRegionFixture() {
			row := v65LatencyResult{Province: slot.Province, Carrier: slot.Carrier}
			for sample := 0; sample < 20; sample++ {
				row.Attempts = append(row.Attempts, HealthSample{MS: number(100 + delta + float64(i+sample))})
			}
			rec, e := v65SafeLatency(row)
			if e != nil {
				return e
			}
			if e = save(rec); e != nil {
				return e
			}
			if e = p(i+1, 18, bytes); e != nil {
				return e
			}
		}
		return nil
	}
	return stages
}

func TestV65PairTwoIndependentWorkerStores(t *testing.T) {
	a, b := v65PairFixture(t, "node-a"), v65PairFixture(t, "node-b")
	c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var startA, startB atomic.Int32
	ad, e := v65StartLocalPair(c, a, b, v65PairFixtureStages(15, 4096, &startA), v65PairFixtureStages(0, 8192, &startB))
	if e != nil {
		t.Fatal(e)
	}
	result := v65PairResult{}
	for c.Err() == nil {
		result, e = v65PairRead(a.store, b.store, ad)
		if e != nil {
			t.Fatal(e)
		}
		if result.Comparable {
			break
		}
		select {
		case <-time.After(10 * time.Millisecond):
		case <-c.Done():
		}
	}
	if !result.Comparable || len(result.Latency) != 18 || result.Latency[0].MedianMS != 15 ||
		result.LeftWireBytes != 4096 || result.RightWireBytes != 8192 || startA.Load() != 1 || startB.Load() != 1 {
		t.Fatalf("independent runs not correctly compared: %+v", result)
	}
	if x, _ := v65PairRead(a.store, a.store, ad); x.Comparable {
		t.Fatal("one node was compared against itself")
	}
	bad := ad
	bad.Batch = randomID()
	if x, e := v65PairRead(a.store, b.store, bad); e != nil || x.Comparable || x.Reason != "not-same-batch" {
		t.Fatalf("different batch was ranked: %+v %v", x, e)
	}
	left, getLeft := v65PairHTTPFixture(t, a, "a")
	right, getRight := v65PairHTTPFixture(t, b, "b")
	defer left.Close()
	defer right.Close()
	if got := getLeft(ad.Left, false); got.Code != 401 {
		t.Fatalf("anonymous pair report leaked: %d", got.Code)
	}
	assertNode := func(read func(string, bool) *httptest.ResponseRecorder, expected, foreign string, bytes uint64) {
		t.Helper()
		got := read(expected, true)
		var data v65PanelState
		if e := json.Unmarshal(got.Body.Bytes(), &data); got.Code != 200 || e != nil || data.Run == nil || data.Run.Bytes != bytes || len(data.Evidence) != 18 {
			t.Fatalf("isolated report mismatch: %d %s %v", got.Code, got.Body.String(), e)
		}
		if got = read(foreign, true); got.Code != 404 {
			t.Fatalf("instance leaked peer report: %d", got.Code)
		}
	}
	assertNode(getLeft, ad.Left, ad.Right, 4096)
	assertNode(getRight, ad.Right, ad.Left, 8192)

}

func TestV65PairDoesNotSendWhenSecondAdmissionFails(t *testing.T) {
	a, b := v65PairFixture(t, "admission-a"), v65PairFixture(t, "admission-b")
	var startA, startB atomic.Int32
	b.closed = true
	if _, e := v65StartLocalPair(context.Background(), a, b, v65PairFixtureStages(0, 1, &startA), v65PairFixtureStages(0, 1, &startB)); e == nil {
		t.Fatal("failed worker admitted")
	}
	c, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if e := a.shutdown(c); e != nil {
		t.Fatal(e)
	}
	if startA.Load() != 0 || startB.Load() != 0 {
		t.Fatalf("half-admitted pair started probing: %d %d", startA.Load(), startB.Load())
	}
}

func v65PairHTTPFixture(t *testing.T, w *v65JobWorker, suffix string) (*httptest.Server, func(string, bool) *httptest.ResponseRecorder) {
	t.Helper()
	if e := schema(w.store.db); e != nil {
		t.Fatal(e)
	}
	key := strings.Repeat(suffix, 43)
	admin := "fixture-local-key-" + suffix
	if _, e := w.store.db.Exec("INSERT INTO sessions VALUES(?,?)", sum(admin+key), time.Now().Add(time.Hour).Unix()); e != nil {
		t.Fatal(e)
	}
	s := &server{db: w.store.db, control: control{admin: admin}, fullHealth: &v65Panel{store: w.store}}
	h := httptest.NewServer(s.handler())
	read := func(id string, authorized bool) *httptest.ResponseRecorder {
		t.Helper()
		req, e := http.NewRequest("GET", h.URL+"/api/health/full?report=1&id="+id, nil)
		if e != nil {
			t.Fatal(e)
		}
		if authorized {
			req.AddCookie(&http.Cookie{Name: "vs_device", Value: key})
		}
		resp, e := h.Client().Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		rec := httptest.NewRecorder()
		rec.WriteHeader(resp.StatusCode)
		if _, e = rec.Body.ReadFrom(resp.Body); e != nil {
			t.Fatal(e)
		}
		return rec
	}
	return h, read
}

func TestV65PairCanUseTwoRealLocalByteMeasurements(t *testing.T) {
	// Two actual loopback receivers, no external traffic. The counters
	// are payload at the receiver, not a simulated wire allowance.
	counter := func(size int) int {
		t.Helper()
		p, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if e != nil {
			t.Fatal(e)
		}
		defer p.Close()
		sender, e := net.DialUDP("udp4", nil, p.LocalAddr().(*net.UDPAddr))
		if e != nil {
			t.Fatal(e)
		}
		defer sender.Close()
		_ = p.SetReadDeadline(time.Now().Add(time.Second))
		if _, e = sender.Write(make([]byte, size)); e != nil {
			t.Fatal(e)
		}
		buf := make([]byte, 2048)
		n, _, e := p.ReadFromUDP(buf)
		if e != nil {
			t.Fatal(e)
		}
		return n
	}
	a, b := counter(700), counter(1100)
	if a != 700 || b != 1100 {
		t.Fatalf("local payload streams were not independent: %d %d", a, b)
	}
}
