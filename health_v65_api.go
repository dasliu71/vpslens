package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"
)

type v65Panel struct {
	store       v65JobStore
	worker      *v65JobWorker
	lifetime    context.Context
	budget      uint64
	unavailable string
	// The factory must fail closed when approved inventory, executors, or
	// metering are missing. No options come from the browser.
	checkReady func() bool
	prepare    func() ([5]v65JobStage, error)
}

type v65PanelState struct {
	Ready       bool
	Unavailable string         `json:",omitempty"`
	Budget      uint64         `json:",omitempty"`
	Run         *v65Job        `json:",omitempty"`
	Evidence    []v65Evidence  `json:",omitempty"`
	Comparison  *v65Comparison `json:",omitempty"`
}

func (s *server) v65FullHealthAPI(w http.ResponseWriter, r *http.Request) {
	p := s.fullHealth
	configured := p != nil && p.worker != nil && p.lifetime != nil && p.prepare != nil && p.checkReady != nil && p.budget > 0 && p.budget <= v65TrialMax
	ready := configured && p.lifetime.Err() == nil && p.checkReady()
	reason := ""
	if !ready && p != nil {
		reason = p.unavailable
		if reason == "" {
			reason = "admission-unavailable"
		}
	}
	if ready && p.worker.manual.Day > 0 && !p.worker.manual.available(p.store.db, time.Now()) {
		ready = false
		reason = "daily-budget"
	}
	if r.Method == http.MethodGet {
		if p == nil {
			jsonOut(w, v65PanelState{})
			return
		}
		q := r.URL.Query()
		days, peak := 7, q.Get("peak") != "0"
		switch q.Get("days") {
		case "", "7":
		case "30":
			days = 30
		default:
			w.WriteHeader(400)
			return
		}
		if q.Get("history") == "1" {
			rows, e := p.store.history(time.Now(), days, peak)
			if e != nil {
				w.WriteHeader(500)
				return
			}
			jsonOut(w, rows)
			return
		}
		id := q.Get("id")
		if id != "" && !healthToken.MatchString(id) {
			w.WriteHeader(400)
			return
		}
		run, e := p.store.read(id)
		if errors.Is(e, sql.ErrNoRows) {
			if id != "" {
				w.WriteHeader(404)
				return
			}
			jsonOut(w, v65PanelState{Ready: ready, Unavailable: reason, Budget: p.budget})
			return
		}
		if e != nil {
			w.WriteHeader(500)
			return
		}
		out := v65PanelState{Ready: ready, Unavailable: reason, Budget: p.budget, Run: &run}
		if id != "" && q.Get("report") == "1" {
			out.Evidence, e = p.store.evidence(run.ID)
			if e != nil {
				w.WriteHeader(500)
				return
			}
			if q.Get("compare") == "1" {
				change, err := p.store.compareLatency(run, days, peak)
				if err != nil {
					w.WriteHeader(500)
					return
				}
				out.Comparison = &change
			}
		}
		jsonOut(w, out)
		return
	}
	if !configured {
		w.WriteHeader(503)
		return
	}
	var in struct {
		Action, ID string
		Confirm    bool
	}
	if decode(http.MaxBytesReader(w, r.Body, 512), &in) != nil || !healthToken.MatchString(in.ID) {
		w.WriteHeader(400)
		return
	}
	switch in.Action {
	case "start":
		if !in.Confirm {
			w.WriteHeader(400)
			return
		}
		if old, e := p.store.read(in.ID); e == nil {
			jsonOut(w, old)
			return
		} else if !errors.Is(e, sql.ErrNoRows) {
			w.WriteHeader(500)
			return
		}
		if !ready {
			w.WriteHeader(503)
			return
		}
		stages, e := p.prepare()
		if e != nil {
			w.WriteHeader(503)
			return
		}
		_, e = p.worker.start(p.lifetime, in.ID, stages)
		if errors.Is(e, errV65Daily) || errors.Is(e, errV65ReceiptUsed) || errors.Is(e, errV65ProbeBusy) {
			w.WriteHeader(409)
			return
		}
		if e != nil {
			w.WriteHeader(500)
			return
		}
		run, e := p.store.read(in.ID)
		if errors.Is(e, sql.ErrNoRows) {
			w.WriteHeader(409)
			return
		}
		if e != nil {
			w.WriteHeader(500)
			return
		}
		jsonOut(w, run)
	case "cancel":
		if !p.worker.stop(in.ID) {
			w.WriteHeader(409)
			return
		}
		w.WriteHeader(202)
	default:
		w.WriteHeader(400)
	}
}
