package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Each agent initiates its own HTTPS exchanges. Only the existing full-check
// state machine can be invoked. Addresses, policies and credentials stay local.
const fullReplyMax = 2 << 20
const remoteFullCeiling = 64 << 20

type fullOp struct {
	Node, Ticket, Method, Query string
	Expires                     int64
	Body                        json.RawMessage `json:",omitempty"`
}
type fullAnswer struct {
	Ticket string
	Status int
	Data   json.RawMessage
}
type fullCall struct {
	op     fullOp
	result chan fullAnswer
}
type fullMailbox struct {
	lock    sync.Mutex
	next    chan fullCall
	pending map[string]chan fullAnswer
	polling bool
}
type fullBridge struct{ boxes sync.Map }

func (s *server) fullBox(name string) *fullMailbox {
	b, _ := s.bridge.boxes.LoadOrStore(name, &fullMailbox{next: make(chan fullCall), pending: make(map[string]chan fullAnswer)})
	return b.(*fullMailbox)
}
func validFullQuery(q url.Values) bool {
	for k, vs := range q {
		if len(vs) != 1 {
			return false
		}
		v := vs[0]
		switch k {
		case "days":
			if v != "7" && v != "30" {
				return false
			}
		case "id":
			if !healthToken.MatchString(v) {
				return false
			}
		case "peak", "report", "compare", "history":
			if v != "0" && v != "1" {
				return false
			}
		default:
			return false
		}
	}
	return true
}
func validFullAction(b []byte) bool {
	var x struct {
		Action, ID string
		Confirm    bool
	}
	return len(b) <= 512 && decode(bytes.NewReader(b), &x) == nil && healthToken.MatchString(x.ID) && ((x.Action == "start" && x.Confirm) || x.Action == "cancel")
}

// Keep the browser endpoint behind the normal session and CSRF middleware.
func (s *server) remoteFull(w http.ResponseWriter, r *http.Request) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	name := q.Get("node")
	if err != nil || len(q["node"]) != 1 || name == "" || name == s.cfg.Name || s.cfg.Agents[name] == "" {
		w.WriteHeader(404)
		return
	}
	q.Del("node")
	if !validFullQuery(q) {
		w.WriteHeader(400)
		return
	}
	op := fullOp{Node: name, Method: r.Method, Ticket: randomID(), Query: q.Encode(), Expires: time.Now().Add(10 * time.Second).Unix()}
	if r.Method == "POST" {
		b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 512))
		if e != nil || len(q) > 0 || !validFullAction(b) {
			w.WriteHeader(400)
			return
		}
		op.Body = b
	} else if r.Method != "GET" {
		w.WriteHeader(405)
		return
	}
	box := s.fullBox(name)
	ch := make(chan fullAnswer, 1)
	box.lock.Lock()
	if len(box.pending) >= 8 {
		box.lock.Unlock()
		w.WriteHeader(429)
		return
	}
	box.pending[op.Ticket] = ch
	box.lock.Unlock()
	defer func() { box.lock.Lock(); delete(box.pending, op.Ticket); box.lock.Unlock() }()
	ctx, cancel := context.WithTimeout(r.Context(), 11*time.Second)
	defer cancel()
	select {
	case box.next <- fullCall{op, ch}:
	case <-ctx.Done():
		w.WriteHeader(504)
		return
	case <-time.After(2 * time.Second):
		w.WriteHeader(503)
		return
	}
	select {
	case a := <-ch:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(a.Status)
		if a.Status == 200 {
			_, _ = w.Write(a.Data)
		}
	case <-ctx.Done():
		w.WriteHeader(504)
	}
}
func (s *server) exchangeFull(w http.ResponseWriter, r *http.Request) {
	name, e := url.PathUnescape(r.Header.Get("X-Node"))
	token := s.cfg.Agents[name]
	if e != nil || token == "" || subtle.ConstantTimeCompare([]byte("Bearer "+token), []byte(r.Header.Get("Authorization"))) != 1 {
		w.WriteHeader(401)
		return
	}
	var a fullAnswer
	if decode(http.MaxBytesReader(w, r.Body, fullReplyMax+1024), &a) != nil {
		w.WriteHeader(400)
		return
	}
	b := s.fullBox(name)
	if a.Ticket != "" {
		switch a.Status {
		case 200, 202, 400, 404, 409, 500, 503:
		default:
			w.WriteHeader(400)
			return
		}
		if len(a.Data) > fullReplyMax || a.Status == 200 && !json.Valid(a.Data) {
			w.WriteHeader(400)
			return
		}
		b.lock.Lock()
		ch := b.pending[a.Ticket]
		delete(b.pending, a.Ticket)
		b.lock.Unlock()
		if ch == nil {
			w.WriteHeader(410)
			return
		}
		ch <- a
		w.WriteHeader(204)
		return
	}
	b.lock.Lock()
	if b.polling {
		b.lock.Unlock()
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	b.polling = true
	b.lock.Unlock()
	defer func() {
		b.lock.Lock()
		b.polling = false
		b.lock.Unlock()
	}()
	select {
	case c := <-b.next:
		jsonOut(w, c.op)
	case <-time.After(8 * time.Second):
		w.WriteHeader(204)
	case <-r.Context().Done():
	}
}

// Run the identical local handler in process, with no socket or generic URL proxy.
func handleFullOp(p *v65Panel, name string, op fullOp) fullAnswer {
	a := fullAnswer{Ticket: op.Ticket, Status: 400}
	now := time.Now().Unix()
	q, e := url.ParseQuery(op.Query)
	if op.Node != name || !healthToken.MatchString(op.Ticket) || e != nil || !validFullQuery(q) || op.Expires <= now || op.Expires > now+15 {
		return a
	}
	if op.Method == "POST" {
		if len(q) > 0 || !validFullAction(op.Body) {
			return a
		}
	} else if op.Method != "GET" || len(op.Body) != 0 {
		return a
	}
	req, _ := http.NewRequest(op.Method, "http://localhost/api/health/full", bytes.NewReader(op.Body))
	req.URL.RawQuery = q.Encode()
	rr := httptest.NewRecorder()
	(&server{fullHealth: p}).v65FullHealthAPI(rr, req)
	a.Status = rr.Code
	if rr.Code == 200 {
		if rr.Body.Len() > fullReplyMax || !json.Valid(rr.Body.Bytes()) {
			a.Status = 500
			return a
		}
		a.Data = rr.Body.Bytes()
	}
	return a
}

func fullClientLoop(ctx context.Context, c Config, p *v65Panel, client *http.Client) {
	u, e := url.Parse(c.Endpoint)
	if e != nil || u.Scheme != "https" || u.Path != "/api/report" || u.User != nil || u.RawQuery != "" {
		return
	}
	u.Path = "/api/full-agent"
	exchange := func(a fullAnswer) (fullOp, error) {
		var op fullOp
		body, e := json.Marshal(a)
		if e != nil {
			return op, e
		}
		r, e := http.NewRequestWithContext(ctx, "POST", u.String(), bytes.NewReader(body))
		if e != nil {
			return op, e
		}
		r.Header.Set("X-Node", url.PathEscape(c.Name))
		r.Header.Set("Authorization", "Bearer "+c.Token)
		r.Header.Set("Content-Type", "application/json")
		res, e := client.Do(r)
		if e != nil {
			return op, e
		}
		defer res.Body.Close()
		if res.StatusCode == 204 {
			return op, nil
		}
		if res.StatusCode != 200 || a.Ticket != "" {
			return op, errors.New("exchange rejected")
		}
		e = decode(io.LimitReader(res.Body, 4096), &op)
		if e != nil || op.Ticket == "" {
			return fullOp{}, errors.New("invalid operation")
		}
		return op, nil
	}
	delay := time.Second
	for ctx.Err() == nil {
		op, err := exchange(fullAnswer{})
		if err == nil && op.Ticket != "" {
			_, err = exchange(handleFullOp(p, c.Name, op))
		}
		if err == nil {
			delay = time.Second
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		if delay < 30*time.Second {
			delay *= 2
		}
	}
}
func remoteExecutor(ctx context.Context, c Config, path string) {
	if !c.EnableFullHealthAgent {
		return
	}
	if !filepath.IsAbs(path) || strings.ContainsAny(path, "?#") || !filepath.IsAbs(c.fullHealthPolicy) {
		log.Print("Full health disabled: need private database and policy")
		return
	}
	db, err := openDB(path)
	if err != nil {
		log.Print("Full health storage unavailable")
		return
	}
	defer db.Close()
	panel, err := v65MakeOptionalPanel(ctx, db, c.fullHealthPolicy)
	if err != nil || panel == nil {
		log.Print("Full health initialization failed")
		return
	}
	// A local hub can opt into a larger interface guard. Never carry that
	// override to the remote agent: preserve history, but disarm execution.
	if panel.budget > remoteFullCeiling {
		panel.worker = nil
		panel.unavailable = "remote-budget-exceeded"
	}
	if panel.worker != nil {
		panel.worker.admit = func() (func(), error) { return v65AdmitAgainstScheduled(c.worker, len(c.Returns) > 0, time.Now()) }
		defer func() {
			wait, done := context.WithTimeout(context.Background(), 5*time.Second)
			defer done()
			_ = panel.worker.shutdown(wait)
		}()
	}
	fullClientLoop(ctx, c, panel, &http.Client{Timeout: 14 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }})
}
