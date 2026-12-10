package jj_test

import (
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func TestParseAnnotate(t *testing.T) {
	raw := []byte(
		`{"commit_id":"1111aaaa","change_id":"vouokxly","change_short":{"prefix":"v","rest":"ouokxly"},"author":{"name":"Alice","email":"a@x.io","timestamp":"2026-12-09T10:00:00Z"},"line_number":1,"original_line_number":1,"first_line_in_hunk":true,"hunk_index":0,"content":"alpha\n"}` + "\n" +
			"\n" +
			`{"commit_id":"2222bbbb","change_id":"qoqyqqut","change_short":{"prefix":"q","rest":"oqyqqut"},"author":{"name":"Bob","email":"b@x.io","timestamp":"2026-12-09T11:00:00Z"},"line_number":2,"original_line_number":3,"first_line_in_hunk":false,"hunk_index":1,"content":"beta\r\n"}` + "\n",
	)
	lines, err := jj.ParseAnnotate(raw)
	if err != nil {
		t.Fatalf("ParseAnnotate unexpected error: %v", err)
	}
	if len(lines) != 2 {
		t.Fatalf("len(lines) = %d, want 2", len(lines))
	}
	if lines[0].CommitID != "1111aaaa" || lines[0].ChangeShort.Prefix != "v" || !lines[0].FirstLineInHunk || lines[0].Content != "alpha" {
		t.Fatalf("line[0] = %+v", lines[0])
	}
	if lines[1].CommitID != "2222bbbb" || lines[1].OriginalLineNumber != 3 || lines[1].FirstLineInHunk || lines[1].Content != "beta" {
		t.Fatalf("line[1] = %+v", lines[1])
	}
}

func TestParseAnnotate_EmptyAndInvalid(t *testing.T) {
	lines, err := jj.ParseAnnotate([]byte("\n  \n"))
	if err != nil {
		t.Fatalf("ParseAnnotate empty unexpected error: %v", err)
	}
	if len(lines) != 0 {
		t.Fatalf("len(lines) = %d, want 0", len(lines))
	}
	if _, err := jj.ParseAnnotate([]byte("{bad-json}\n")); err == nil {
		t.Fatal("expected error on invalid JSON line")
	}
}
