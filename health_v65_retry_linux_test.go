//go:build linux

package main

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestV65RetrySelectsOnlyWhollyFailedInternationalStage(t *testing.T) {
	targets := v65WorkflowInventory()
	rows := []v65Evidence{{Stage: 4, Slot: "01", Speed: &v65PublicSpeed{Status: "measurement-failed"}}}
	for i := 1; i <= 8; i++ {
		rows = append(rows, v65Evidence{Stage: 5, Slot: fmt.Sprintf("%02d", i), Speed: &v65PublicSpeed{Status: "sample-failed"}})
	}
	want, err := v65FailedInternational(targets, rows)
	if err != nil || len(want) != 8 {
		t.Fatalf("missing targeted retries: %v %v", want, err)
	}
	if want[0].target.Kind != "international" || want[0].ordinal != 1 {
		t.Fatal("domestic measurement leaked into the retry")
	}
	if _, e := v65FailedInternational(targets, rows[:8]); e == nil {
		t.Fatal("a partially attempted stage cannot be retried automatically")
	}
	rows[1].Speed.Status = "complete"
	if _, e := v65FailedInternational(targets, rows); e == nil {
		t.Fatal("legacy redacted report cannot identify which reordered target already passed")
	}
}

func TestV65RetryReceiptAndSourceAreSingleUse(t *testing.T) {
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := v65JobStore{db}
	if err = store.initialize(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := store.start("ongoing-full-job-one", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := v65ClaimInternationalRetry(ctx, db, "old-job-1234567890", "receipt-001"); err != errV65ProbeBusy {
		t.Fatalf("concurrent full run was not respected: %v", err)
	}
	if err := store.recover(time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := v65ClaimInternationalRetry(ctx, db, "old-job-1234567890", "receipt-001"); err != nil {
		t.Fatal(err)
	}
	if err := v65ClaimInternationalRetry(ctx, db, "old-job-1234567890", "receipt-002"); err != errV65ReceiptUsed {
		t.Fatalf("source run was reusable: %v", err)
	}
	if store.receiptUnused("receipt-001") {
		t.Fatal("the normal full-run executor could reuse the consumed receipt")
	}
}
