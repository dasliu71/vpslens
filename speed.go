package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type meter struct {
	mu               sync.Mutex
	reset            int64
	used             int64
	active, requests int
}

func ticket(key, node string, expires int64) string {
	mac := hmac.New(sha256.New, []byte(key))
	fmt.Fprintf(mac, "vpslens/measure/%s/%d", node, expires)
	return strconv.FormatInt(expires, 10) + "." + hex.EncodeToString(mac.Sum(nil))
}
func (m *meter) serve(w http.ResponseWriter, r *http.Request, key string, c Config) {
	w.Header().Set("Cache-Control", "no-store, no-transform")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if origin := r.Header.Get("Origin"); origin != "" && origin == c.PanelOrigin {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Access-Control-Allow-Methods", "POST")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Measure")
		w.Header().Set("Access-Control-Max-Age", "300")
		w.Header().Set("Access-Control-Expose-Headers", "X-Received-Bytes")
		w.Header().Set("Vary", "Origin")
		if r.Method == "OPTIONS" {
			w.WriteHeader(204)
			return
		}
	}
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	raw := r.Header.Get("X-Measure")
	ts, _, _ := strings.Cut(raw, ".")
	exp, _ := strconv.ParseInt(ts, 10, 64)
	now := time.Now().Unix()
	if key == "" || exp <= now || exp > now+300 || !hmac.Equal([]byte(raw), []byte(ticket(key, c.Name, exp))) {
		w.WriteHeader(401)
		return
	}
	n, e := strconv.ParseInt(r.URL.Query().Get("bytes"), 10, 64)
	// Tunnels can forward uploads with chunked encoding. Reserve the declared
	// size before reading, enforce the cap and verify the exact byte count.
	length := r.ContentLength
	if rawSize := r.URL.Query().Get("upload"); rawSize != "" {
		want, err := strconv.ParseInt(rawSize, 10, 64)
		if err != nil || want < 0 || (length >= 0 && want != length) {
			w.WriteHeader(400)
			return
		}
		length = want
	}
	if e != nil || n < 0 || n > 8<<20 || length < 0 || length > 2<<20 || n > 0 && length != 0 {
		w.WriteHeader(400)
		return
	}
	maxBytes := int64(c.HourlyMiB)
	if maxBytes == 0 {
		maxBytes = 128
	}
	m.mu.Lock()
	if now >= m.reset {
		m.used = 0
		m.requests = 0
		m.reset = now + 3600
	}
	total := length + n
	if m.used+total > maxBytes<<20 || m.active >= 3 || m.requests >= 600 {
		m.mu.Unlock()
		w.WriteHeader(429)
		return
	}
	m.used += total
	m.active++
	m.requests++
	m.mu.Unlock()
	defer func() { m.mu.Lock(); m.active--; m.mu.Unlock() }()
	if length > 0 || r.ContentLength < 0 {
		size, e := io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, length))
		if e != nil || size != length {
			w.WriteHeader(400)
			return
		}
	}
	w.Header().Set("X-Received-Bytes", strconv.FormatInt(length, 10))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(n, 10))
	if n > 0 {
		io.CopyN(w, rand.Reader, n)
	} else {
		w.WriteHeader(204)
	}
}
func agentMeter(ctx context.Context, c Config) (func(), error) {
	if c.SpeedPort == 0 {
		return func() {}, nil
	}
	ln, e := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", c.SpeedPort))
	if e != nil {
		return nil, e
	}
	m := &meter{}
	mux := http.NewServeMux()
	mux.HandleFunc("/measure", func(w http.ResponseWriter, r *http.Request) {
		if c.worker != nil {
			if !c.worker.diagnostic.TryRLock() {
				w.WriteHeader(409)
				return
			}
			defer c.worker.diagnostic.RUnlock()
		}
		m.serve(w, r, c.Token, c)
	})
	h := http.Server{Handler: mux, ReadTimeout: 25 * time.Second, WriteTimeout: 50 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 4096}
	go h.Serve(ln)
	return func() { h.Close() }, nil
}
func (s *server) known(id string) bool { return id == s.cfg.Name || s.cfg.Agents[id] != "" }
func (s *server) sessionTicket(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("node")
	key := s.cfg.Agents[id]
	origin := s.cfg.SpeedOrigins[id]
	if id == s.cfg.Name {
		key = s.admin
	} else if origin == "" || key == "" {
		w.WriteHeader(422)
		return
	}
	jsonOut(w, map[string]any{"Endpoint": origin + "/measure", "Token": ticket(key, id, time.Now().Unix()+240)})
}

type Speed struct {
	Failure                           string `json:",omitempty"`
	Node, Network, Path, Mode, Batch  string
	At                                int64
	Latency, Jitter, Down, Up, Loaded *float64
	Errors, Attempts                  int
}

func (b Speed) valid() bool {
	if b.Failure != "" {
		phase, reason, _ := strings.Cut(b.Failure, "/")
		if (phase != "ping" && phase != "down" && phase != "up") || !validFailure(reason) {
			return false
		}
	}
	if !label.MatchString(b.Network) || !label.MatchString(b.Batch) || (b.Path != "unknown" && b.Path != "direct" && b.Path != "proxy") ||
		(b.Mode != "quick" && b.Mode != "standard" && b.Mode != "deep") || b.Attempts < 1 || b.Attempts > 50 || b.Errors < 0 || b.Errors > b.Attempts {
		return false
	}
	for _, v := range []*float64{b.Latency, b.Jitter, b.Down, b.Up, b.Loaded} {
		if v != nil && (*v < 0 || *v > 10000000) {
			return false
		}
	}
	return true
}
func (s *server) speedAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		var b Speed
		if decode(http.MaxBytesReader(w, r.Body, 2048), &b) != nil || !s.known(b.Node) || !b.valid() {
			w.WriteHeader(400)
			return
		}
		b.At = time.Now().Unix()
		data, _ := json.Marshal(b)
		if _, e := s.db.Exec("INSERT INTO speeds(node,stamp,body) VALUES(?,?,?)", b.Node, b.At, data); e != nil {
			w.WriteHeader(500)
			return
		}
		w.WriteHeader(204)
		return
	}
	list := []Speed{}
	rows, e := s.db.Query("SELECT body FROM speeds WHERE stamp>? ORDER BY id DESC LIMIT 1000", time.Now().Unix()-30*day)
	if e != nil {
		w.WriteHeader(500)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var b Speed
		if rows.Scan(&raw) == nil && json.Unmarshal(raw, &b) == nil && s.known(b.Node) {
			list = append(list, b)
		}
	}
	jsonOut(w, list)
}

func validFailure(s string) bool {
	switch s {
	case "timeout", "network", "length", "route", "abort":
		return true
	}
	n, e := strconv.Atoi(s)
	return e == nil && n >= 400 && n < 600 && len(s) == 3
}
