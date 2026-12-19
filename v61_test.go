package main

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCalibrationLiveAndRollover(t *testing.T) {
	db := testDB(t)
	now := time.Now().Unix()
	p := Plan{ResetDay: time.Now().UTC().Day()%28 + 2, LimitGB: 1000, Mode: "both"}
	if time.Unix(p.window(now).From, 0).After(time.Unix(now-240, 0)) {
		p.ResetDay = 15
	}
	s := newServer(db, Config{Name: "n", Plans: map[string]Plan{"n": p}})
	n := s.nodes["n"]
	n.Live = Values{"tx": number(5), "rx": number(6)}
	n.At, n.pendingSince = now, now-5
	n.pending = Values{"txBytes": number(100), "rxBytes": number(200)}
	s.nodes["n"] = n
	from := p.window(now).From
	auth := authenticated(t, s, "http://localhost/api/live")
	post := func(data string, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", "http://localhost/api/calibrate?node=n", strings.NewReader(data))
		r.AddCookie(auth.Cookies()[0])
		r.Header.Set("X-VPSLens", "1")
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("calibration HTTP %d, want %d", w.Code, want)
		}
	}
	post(`{"From":1,"GB":1}`, 409)
	post(fmt.Sprintf(`{"From":%d,"GB":-1}`, from), 400)
	post(fmt.Sprintf(`{"From":%d,"GB":1.5}`, from), 204)
	check := func(want float64) {
		t.Helper()
		u := s.list(now)[0].Usage
		if u == nil || u.Used == nil || *u.Used != want {
			t.Fatalf("bad live total, want %f, got %+v", want, u)
		}
	}
	check(1.5e9)
	n.pending["txBytes"] = number(150)
	check(1.5e9 + 50)
	if err := save(db, "n", now, n.pending); err != nil {
		t.Fatal(err)
	}
	n.pending = nil
	n.committed = now
	s.nodes["n"] = n
	check(1.5e9 + 50)
	if now+300 < p.window(now).Until {
		missing, err := usage(db, "n", p, now+300)
		if err != nil || !missing.Gap {
			t.Fatal("gap after calibration not reported", err)
		}
	}
	next, err := usage(db, "n", p, p.window(now).Until)
	if err != nil || next.Calibration != nil {
		t.Fatal("stale baseline", err)
	}
	post(fmt.Sprintf(`{"From":%d,"Clear":true}`, from), 204)
	check(350)
	n.At = now - 30
	s.nodes["n"] = n
	post(fmt.Sprintf(`{"From":%d,"GB":1}`, from), 409)
}

func TestTransitEvidence(t *testing.T) {
	end := Hop{Address: "59.43.1.0/24", AS: 4809}
	for _, c := range []struct {
		addr string
		as   uint32
		want string
	}{
		{"1.48.0.1", 4134, ""}, {"59.43.1.0/24", 0, "CN2?"}, {"59.43.2.0/24", 4134, ""},
		{"59.43.2.0/24", 4809, "CN2"}, {"202.97.1.1", 4134, "163"}, {"", 4809, ""},
	} {
		x := Trace{Family: "IPv4", Reached: true, Hops: []Hop{{Address: c.addr, AS: c.as}, end}}
		x.summarize()
		if x.Segment != c.want || x.Hops[1].Evidence != "" {
			t.Fatalf("%+v", x)
		}
		if (x.Segment == "" || strings.Contains(x.Segment, "?")) && x.signature() != "" {
			t.Fatal("weak evidence")
		}
	}
	a := Trace{Label: "edge", Family: "IPv4", Reached: true, Segment: "CN2"}
	b := a
	b.Reached = false
	for _, v := range []struct {
		rows []Trace
		want int
	}{{[]Trace{a, a, a}, 3}, {[]Trace{a, b, a}, 1}, {[]Trace{b, a, a}, 0}} {
		repeats(v.rows)
		if v.rows[0].Repeat != v.want {
			t.Fatal(v.rows)
		}
	}
}

func TestMeterChunked(t *testing.T) {
	var m meter
	for _, tc := range []struct {
		size, body string
		want       int
	}{{"3", "abc", 204}, {"3", "ab", 400}, {"3", "abcd", 400}, {"2097153", "", 400}, {"0", "abc", 400}, {"", "abc", 400}} {
		r := httptest.NewRequest("POST", "http://localhost/measure?bytes=0&upload="+tc.size, strings.NewReader(tc.body))
		r.ContentLength = -1
		r.Header.Set("X-Measure", ticket("k", "node", time.Now().Unix()+60))
		w := httptest.NewRecorder()
		m.serve(w, r, "k", Config{Name: "node"})
		if w.Code != tc.want || tc.want == 204 && w.Header().Get("X-Received-Bytes") != tc.size {
			t.Fatal(tc, w.Code)
		}
	}
}

func TestBackboneAndLastNetwork(t *testing.T) {
	x := Trace{Reached: true, Family: "IPv4", Hops: []Hop{
		{AS: 4134, Address: "1.48.0.0/24"}, {Address: "59.43.1.0/24"}, {Address: "59.43.1.0/24"}, {Address: "59.43.2.0/24"}, {AS: 9808, Address: "1.1.1.0/24"},
	}}
	x.summarize()
	if x.Segment != "CN2?" || x.CN2Prefixes != 2 || x.Tail != "移动 CMNET" || x.signature() != "" {
		t.Fatal(x)
	}
	x.Hops[3].AS = 4809
	x.summarize()
	if x.Segment != "CN2" || x.signature() != "IPv4 CN2" {
		t.Fatal(x)
	}
	x.Hops[2].AS = 4134
	x.summarize()
	if !x.Conflict || x.signature() != "" {
		t.Fatal(x)
	}
}
