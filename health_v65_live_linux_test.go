//go:build linux

package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestV65LoadLivePolicyRejectsSharedWritableOrLink(t *testing.T) {
	d := t.TempDir()
	value := v65LiveConfig{Approval: v65ApprovalFixture(time.Now().UTC()), IPerfProvenanceURL: "https://example.com/fixture"}
	b, e := json.Marshal(value)
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(d, "policy.json")
	if e = os.WriteFile(path, b, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = v65OpenLiveConfig(path); e != nil {
		t.Fatalf("valid schema receipt: %v", e)
	}
	alias := filepath.Join(d, "linked-policy.json")
	if e = os.Symlink(path, alias); e != nil {
		t.Fatal(e)
	}
	if _, e = v65OpenLiveConfig(alias); !errors.Is(e, errV65Approval) {
		t.Fatalf("symlink accepted: %v", e)
	}
	if e = os.Chmod(path, 0666); e != nil {
		t.Fatal(e)
	}
	if _, e = v65OpenLiveConfig(path); !errors.Is(e, errV65Approval) {
		t.Fatalf("shared writable accepted: %v", e)
	}
}

func TestV65ObsoleteApprovalDoesNotHideHistoryOrResumeTraffic(t *testing.T) {
	db, e := sql.Open("sqlite3", filepath.Join(t.TempDir(), "history.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	store := v65JobStore{db}
	if e := store.initialize(); e != nil {
		t.Fatal(e)
	}
	const id = "isolated-history-12345"
	now := time.Now().UTC()
	if _, e := store.start(id, now.Add(-4*time.Hour)); e != nil {
		t.Fatal(e)
	}
	cfg := v65LiveConfig{Approval: v65ApprovalFixture(now.Add(-4 * time.Hour)), IPerfProvenanceURL: "https://example.com/fixture"}
	b, e := json.Marshal(cfg)
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "expired.json")
	if e := os.WriteFile(path, b, 0600); e != nil {
		t.Fatal(e)
	}
	for _, file := range []string{path, ""} {
		p, e := v65MakeOptionalPanel(context.Background(), db, file)
		if e != nil || p == nil || p.worker != nil {
			t.Fatalf("history not isolated without approval: %v", e)
		}
		row, e := p.store.read(id)
		if e != nil || row.State != "interrupted" {
			t.Fatalf("last durable task unrecognizable: %+v %v", row, e)
		}
		s := server{fullHealth: p}
		read := httptest.NewRecorder()
		s.v65FullHealthAPI(read, httptest.NewRequest("GET", "/api/health/full?id="+id+"&report=1", nil))
		if read.Code != 200 || !strings.Contains(read.Body.String(), "approval-unavailable") || !strings.Contains(read.Body.String(), "interrupted") {
			t.Fatalf("readback: %d %s", read.Code, read.Body.String())
		}
		post := httptest.NewRecorder()
		s.v65FullHealthAPI(post, httptest.NewRequest("POST", "/api/health/full", strings.NewReader(`{"Action":"start","ID":"test-new-task-12234","Confirm":true}`)))
		if post.Code != 503 {
			t.Fatalf("an expired or removed policy must block new probes: %d", post.Code)
		}
	}
}

func TestV65CompanionOptInPreservesExistingConfigAndExplicitPrecedence(t *testing.T) {
	config := filepath.Join(t.TempDir(), "main.json")
	if f := fullHealthPolicyPath("", config); f != "" {
		t.Fatalf("unexpected default policy %q", f)
	}
	companion := config + ".full-health.json"
	if e := os.WriteFile(companion, []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if f := fullHealthPolicyPath("", config); f != companion {
		t.Fatalf("explicit companion not discovered: %q", f)
	}
	if f := fullHealthPolicyPath("/custom/policy.json", config); f != "/custom/policy.json" {
		t.Fatalf("CLI path not preserved: %q", f)
	}
}
