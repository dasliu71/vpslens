//go:build linux

package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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
