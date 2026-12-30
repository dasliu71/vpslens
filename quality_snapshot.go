package main

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"time"
)

type qualityHop struct {
	TTL  int      `json:"ttl"`
	ASN  *int     `json:"asn,omitempty"`
	MS   *float64 `json:"ms"`
	Loss *float64 `json:"loss,omitempty"`
}
type qualityPoint struct {
	At      int64        `json:"at"`
	Status  string       `json:"status"`
	MS      *float64     `json:"ms,omitempty"`
	TLSMS   *float64     `json:"tls_ms,omitempty"`
	Reached bool         `json:"reached,omitempty"`
	Hops    []qualityHop `json:"hops,omitempty"`
	Clues   []string     `json:"clues,omitempty"`
}
type qualitySummary struct {
	TLSP50   *float64 `json:"tls_p50,omitempty"`
	TLSP95   *float64 `json:"tls_p95,omitempty"`
	Planned  int      `json:"planned"`
	Observed int      `json:"observed"`
	Success  int      `json:"success"`
	Failed   int      `json:"failed"`
	Missing  int      `json:"missing"`
	P50      *float64 `json:"p50"`
	P95      *float64 `json:"p95"`
}
type qualityDaily struct {
	At int64 `json:"at"`
	qualitySummary
}
type qualitySeries struct {
	Daily      []qualityDaily  `json:"daily,omitempty"`
	Label      string          `json:"label"`
	Region     string          `json:"region"`
	Carrier    string          `json:"carrier"`
	Family     int             `json:"family"`
	Kind       string          `json:"kind"`
	Generation string          `json:"generation"`
	Summary    *qualitySummary `json:"summary,omitempty"`
	History    []qualityPoint  `json:"history"`
}
type qualityPath struct {
	Path  []int `json:"path"`
	Count int   `json:"count"`
}
type qualityExternal struct {
	CommonPaths      *int          `json:"common_paths,omitempty"`
	ChangedPaths     *int          `json:"changed_paths,omitempty"`
	At               int64         `json:"at"`
	Family           int           `json:"family"`
	Kind             string        `json:"kind"`
	Label            string        `json:"label"`
	Status           string        `json:"status"`
	Summary          string        `json:"summary"`
	Origins          []int         `json:"origins,omitempty"`
	Paths            []qualityPath `json:"paths,omitempty"`
	ObservedPaths    int           `json:"observed_paths,omitempty"`
	DatasetTimestamp string        `json:"dataset_timestamp,omitempty"`
	FeedTimestamp    string        `json:"feed_timestamp,omitempty"`
	Credit           string        `json:"credit,omitempty"`
	Source           string        `json:"source,omitempty"`
	Hops             []qualityHop  `json:"hops,omitempty"`
}
type qualityHost struct {
	At    int64    `json:"at"`
	Steal *float64 `json:"steal"`
	Load  *float64 `json:"load"`
}

// The collector publishes a bounded, redacted snapshot; no executable or
// network request is accepted from the browser. The session gate protects it.
func (s *server) qualitySnapshotAPI(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		w.WriteHeader(400)
		return
	}
	path := s.cfg.QualitySnapshot
	if path == "" {
		w.WriteHeader(404)
		return
	}
	pre, err := os.Lstat(path)
	if err != nil || !pre.Mode().IsRegular() || pre.Size() > 2_000_000 {
		w.WriteHeader(503)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > 2_000_000 {
		w.WriteHeader(503)
		return
	}
	b, err := io.ReadAll(io.LimitReader(f, 2_000_001))
	if err != nil || len(b) > 2_000_000 {
		w.WriteHeader(503)
		return
	}
	var v struct {
		Schema   int               `json:"schema"`
		At       int64             `json:"at"`
		Series   []qualitySeries   `json:"series"`
		Routes   []qualitySeries   `json:"routes"`
		External []qualityExternal `json:"external"`
		Host     []qualityHost     `json:"host"`
	}
	if decode(bytes.NewReader(b), &v) != nil || v.Schema != 1 || v.At <= 0 || v.At > time.Now().Unix()+60 || len(v.Series)+len(v.Routes) > 274 || len(v.External) > 120 || len(v.Host) > 288 {
		w.WriteHeader(503)
		return
	}
	// Do not relay arbitrary top-level fields (configuration or secrets).
	jsonOut(w, v)
}
