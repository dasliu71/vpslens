package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

const v65EvidenceTable = `CREATE TABLE IF NOT EXISTS health_full_evidence (
	run_id TEXT NOT NULL,
	stage INTEGER NOT NULL CHECK(stage BETWEEN 1 AND 5),
	slot TEXT NOT NULL,
	body TEXT NOT NULL CHECK(length(body)<=4096),
	PRIMARY KEY(run_id,stage,slot)
);`

type v65PacketEvidence struct {
	Protocol                                                string
	IPv4Bytes, PayloadBytes                                 int
	DontFragment, ExactEcho, ExactPortUnreachable, Loopback bool
	Status                                                  string
}

type v65PublicLocal struct {
	MTU                 int
	Congestion, Queue   string
	TCPReceive, TCPSend []uint64           `json:",omitempty"`
	Packet              *v65PacketEvidence `json:",omitempty"`
}

// No interface name, routing table, local address or loose command output
// becomes part of the shareable report.
func v65LocalReport(settings NetworkSettings) v65PublicLocal {
	b := v65PublicLocal{MTU: settings.MTU}
	if slices.Contains([]string{"bbr", "cubic", "reno", "dctcp", "vegas", "westwood"}, settings.Congestion) {
		b.Congestion = settings.Congestion
	}
	if slices.Contains([]string{"fq", "fq_codel", "pfifo_fast", "cake", "noqueue", "mq"}, settings.DefaultQueue) {
		b.Queue = settings.DefaultQueue
	}
	buffers := func(input string) []uint64 {
		fields := strings.Fields(input)
		if len(fields) != 3 {
			return nil
		}
		arr := make([]uint64, 3)
		for i, v := range fields {
			n, e := strconv.ParseUint(v, 10, 32)
			if e != nil || n > 1<<31 || i > 0 && n < arr[i-1] {
				return nil
			}
			arr[i] = n
		}
		return arr
	}
	b.TCPReceive, b.TCPSend = buffers(settings.TCPReceive), buffers(settings.TCPSend)
	return b
}

type v65Evidence struct {
	Local   *v65PublicLocal `json:",omitempty"`
	Stage   int
	Slot    string
	Latency *v65PublicLatency `json:",omitempty"`
	Route   *v65PublicRoute   `json:",omitempty"`
	Speed   *v65PublicSpeed   `json:",omitempty"`
}

type v65PublicLatency struct {
	Province, Carrier string
	Attempts          []HealthSample
	Stats             v65LatencyStats
}

type v65PublicHop struct {
	TTL   int
	AS    uint32   `json:",omitempty"`
	RTTMS *float64 `json:",omitempty"`
}
type v65PublicRoute struct {
	Access, Backbone                      string `json:",omitempty"`
	EntranceVerified, ConflictingEvidence bool
	Hops                                  []v65PublicHop `json:",omitempty"`
	Province, Carrier, Protocol, Status   string
	At                                    int64
	Reached                               bool
	Visible                               int
	AS                                    []uint32
}

type v65PublicSpeed struct {
	Backup            bool `json:",omitempty"`
	ObservedWireBytes uint64
	WireReliable      bool
	Carrier           string             `json:",omitempty"`
	Upload, Download  *v65TransferSample `json:",omitempty"`
	Status            string
	FailureReason     string `json:",omitempty"`
}

func (s v65JobStore) saveEvidence(job v65Job, entry v65Evidence) error {
	if job.Stage != entry.Stage || job.State != "running" {
		return errV65Stale
	}
	b, e := json.Marshal(entry)
	if e != nil || len(b) > 4096 {
		return errors.New("invalid diagnostic evidence")
	}
	result, e := s.db.Exec(`INSERT INTO health_full_evidence(run_id,stage,slot,body)
		SELECT id,stage,?,? FROM health_full_runs WHERE id=? AND stage=? AND rev=? AND state='running'
		ON CONFLICT(run_id,stage,slot) DO UPDATE SET body=excluded.body`, entry.Slot, b, job.ID, entry.Stage, job.Revision)
	return v65RequireWrite(result, e)
}

func (s v65JobStore) evidence(id string) ([]v65Evidence, error) {
	rows, e := s.db.Query(`SELECT body FROM health_full_evidence WHERE run_id=? ORDER BY stage,slot LIMIT 63`, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := make([]v65Evidence, 0)
	for rows.Next() {
		var raw []byte
		var record v65Evidence
		if e = rows.Scan(&raw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &record); e != nil {
			return nil, e
		}
		out = append(out, record)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	return out, nil
}

func v65SafeLatency(row v65LatencyResult) (v65Evidence, error) {
	if !slices.Contains(healthRegions, row.Province) || !slices.Contains(healthCarriers, row.Carrier) || len(row.Attempts) > 20 {
		return v65Evidence{}, errors.New("invalid latency evidence")
	}
	clean := v65PublicLatency{Province: row.Province, Carrier: row.Carrier, Attempts: make([]HealthSample, 0, len(row.Attempts))}
	for _, a := range row.Attempts {
		if a.Failure == "" && a.MS != nil && !math.IsNaN(*a.MS) && *a.MS >= 0 && *a.MS <= 60000 {
			clean.Attempts = append(clean.Attempts, HealthSample{MS: number(*a.MS)})
		} else {
			reason := a.Failure
			if !slices.Contains([]string{"timeout", "cancelled", "refused", "permission", "unavailable"}, reason) {
				reason = "unavailable"
			}
			clean.Attempts = append(clean.Attempts, HealthSample{Failure: reason})
		}
	}
	clean.Stats = v65Summarize(clean.Attempts)
	return v65Evidence{Stage: 2, Slot: row.Province + "/" + row.Carrier, Latency: &clean}, nil
}

func v65SafeRoute(row v65RouteResult) (v65Evidence, error) {
	if !slices.Contains(healthRegions, row.Province) || !slices.Contains(healthCarriers, row.Carrier) ||
		!slices.Contains([]string{"tcp", "udp"}, row.Protocol) ||
		!slices.Contains([]string{"reached", "unconfirmed", "not-run", "cancelled", "tool-timeout", "tool-failed", "missing-evidence", "endpoint-only"}, row.Status) {
		return v65Evidence{}, errors.New("invalid route evidence")
	}
	clean := v65PublicRoute{Province: row.Province, Carrier: row.Carrier, Protocol: row.Protocol, Status: row.Status, At: row.Started}
	if row.Trace != nil {
		clean.Reached = row.Trace.Reached && (row.Status == "reached" || row.Status == "endpoint-only")
		clean.Visible = min(64, max(0, row.Trace.Visible))
		cleanHopLabel := func(v string) string {
			for _, as := range []uint32{4134, 4809, 23764, 9929, 10099, 4837, 58453, 58807, 9808} {
				if v == routeNetwork(as) {
					return v
				}
			}
			if v == "CN2 clues" {
				return v
			}
			return ""
		}
		if proof := row.Trace.Details; proof != nil && row.Status != "endpoint-only" {
			clean.ConflictingEvidence = proof.Conflict
			if !proof.Conflict {
				clean.Backbone = cleanHopLabel(proof.International)
				if clean.Reached {
					clean.Access = cleanHopLabel(proof.Access)
				}
				clean.EntranceVerified = proof.EntranceNetwork != 0 && proof.Source != "" && proof.Revision != ""
			}
		}
		for _, hop := range row.Trace.Hops[:min(64, len(row.Trace.Hops))] {
			if hop.TTL > 0 && hop.TTL <= 64 {
				h := v65PublicHop{TTL: hop.TTL, AS: hop.AS}
				if hop.MS != nil && *hop.MS >= 0 && *hop.MS <= 60000 {
					h.RTTMS = number(*hop.MS)
				}
				clean.Hops = append(clean.Hops, h)
			}
			if hop.AS != 0 && (len(clean.AS) == 0 || clean.AS[len(clean.AS)-1] != hop.AS) {
				clean.AS = append(clean.AS, hop.AS)
			}
		}
	}
	return v65Evidence{Stage: 3, Slot: row.Province + "/" + row.Carrier + "/" + row.Protocol, Route: &clean}, nil
}

func v65SafeThroughput(stage, ordinal int, carrier string, r v65ThroughputResult) (v65Evidence, error) {
	if stage != 4 && stage != 5 || ordinal < 1 || ordinal > 12 || stage == 4 && ordinal > 10 ||
		stage == 4 && !slices.Contains(healthCarriers, carrier) || stage == 5 && carrier != "" ||
		!slices.Contains([]string{"complete", "not-approved", "traffic-meter-unavailable", "cancelled", "traffic-budget", "site-budget", "timeout", "warmup-failed", "sample-failed", "measurement-failed", "invalid-sample"}, r.Status) {
		return v65Evidence{}, errors.New("invalid throughput evidence")
	}
	reason := r.FailureReason
	if r.Status != "warmup-failed" && r.Status != "sample-failed" || !slices.Contains([]string{
		"server-busy", "connection-reset", "connect-failed", "tool-reported-error", "result-metadata-mismatch", "sample-counters-invalid", "result-json-invalid", "tool-result-unavailable",
	}, reason) {
		reason = ""
	}
	return v65Evidence{Stage: stage, Slot: fmt.Sprintf("%02d", ordinal), Speed: &v65PublicSpeed{Carrier: carrier, Upload: r.Upload, Download: r.Download, Status: r.Status, FailureReason: reason, ObservedWireBytes: r.ObservedWireBytes, WireReliable: r.WireReliable}}, nil
}
