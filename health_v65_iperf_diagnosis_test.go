package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestV65IPerfFailureDiagnosticDoesNotExportToolText(t *testing.T) {
	for _, tt := range []struct{ message, reason string }{
		{"the server is busy running a test. try again later", "server-busy"},
		{"unable to receive control message: Connection reset by peer", "connection-reset"},
		{"unable to connect to server: private.example", "connect-failed"},
		{"unknown peer error from private.example", "tool-reported-error"},
	} {
		raw, _ := json.Marshal(map[string]string{"error": tt.message})
		err := errors.Join(errV65Warmup, v65IPerfReportedError(raw))
		reason := v65IPerfFailureReason(err)
		if reason != tt.reason {
			t.Fatalf("got %q, want %q", reason, tt.reason)
		}
		ev, err := v65SafeThroughput(5, 1, "", v65ThroughputResult{Status: "warmup-failed", FailureReason: reason})
		out, _ := json.Marshal(ev)
		if err != nil || ev.Speed.FailureReason != tt.reason || strings.Contains(string(out), tt.message) || strings.Contains(string(out), "private.example") {
			t.Fatalf("unsafe or missing diagnostic: %s", out)
		}
	}
	ev, err := v65SafeThroughput(5, 1, "", v65ThroughputResult{Status: "warmup-failed", FailureReason: "private.example"})
	if err != nil || ev.Speed.FailureReason != "" {
		t.Fatal("unrecognized diagnostic was not dropped")
	}
}
