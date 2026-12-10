package jj_test

import (
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func TestParseEvolog(t *testing.T) {
	input := "" +
		`{"commit":{"commit_id":"c2","parents":["p1"],"change_id":"ch1","description":"v2 title\n\nbody","author":{"name":"Alice","email":"a@x.io","timestamp":"2026-12-09T10:00:00Z"},"committer":{"name":"Alice","email":"a@x.io","timestamp":"2026-12-09T10:01:00Z"}},"operation":{"id":"op2","parents":["op1"],"time":{"start":"2026-12-09T10:01:00Z","end":"2026-12-09T10:01:01Z"},"description":"snapshot working copy","hostname":"dev","username":"alice","is_snapshot":true,"workspace_name":"default"},"predecessors":["c1"],"inter_diff":"diff --git a/f.txt b/f.txt\n--- a/f.txt\n+++ b/f.txt\n@@ -1 +1 @@\n-old\n+new\n"}` + "\r\n" +
		`{"commit":{"commit_id":"c1","parents":["p1"],"change_id":"ch1","description":"v1","author":{"name":"Bob","email":"b@x.io","timestamp":"2026-12-09T09:00:00Z"},"committer":{"name":"Bob","email":"b@x.io","timestamp":"2026-12-09T09:00:00Z"}},"operation":null,"predecessors":[],"inter_diff":""}` + "\n"

	got, err := jj.ParseEvolog([]byte(input))
	if err != nil {
		t.Fatalf("ParseEvolog failed: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len(got) = %d, want 2", len(got))
	}
	if got[0].Commit.CommitID != "c2" || got[0].Commit.FirstLineSubject() != "v2 title" {
		t.Fatalf("entry 0 commit mismatch: %+v", got[0].Commit)
	}
	if got[0].Operation == nil || got[0].Operation.ID != "op2" || !got[0].Operation.IsSnapshot {
		t.Fatalf("entry 0 op mismatch: %+v", got[0].Operation)
	}
	if len(got[0].Predecessors) != 1 || got[0].Predecessors[0] != "c1" || got[0].InterDiff == "" {
		t.Fatalf("entry 0 preds/diff mismatch: %+v", got[0])
	}
	if got[1].Operation != nil || got[1].Commit.CommitID != "c1" {
		t.Fatalf("expected entry 1 nil Operation for imported commit, got %+v", got[1])
	}
}

func TestParseEvolog_EmptyAndErrors(t *testing.T) {
	got, err := jj.ParseEvolog([]byte("\r\n"))
	if err != nil {
		t.Fatalf("ParseEvolog empty failed: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected 0 entries, got %d", len(got))
	}

	for _, bad := range []string{`{invalid`, `{"commit":{"change_id":"ch1"},"operation":null}`} {
		if _, err := jj.ParseEvolog([]byte(bad)); err == nil {
			t.Fatalf("ParseEvolog(%q) unexpectedly succeeded", bad)
		}
	}
}
