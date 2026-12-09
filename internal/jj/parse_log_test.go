package jj_test

import (
	"strings"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func TestParseLog_MultiWorkspaceDivergentAndDelimiter(t *testing.T) {
	input := strings.Join([]string{
		`@  ` + "\x1f" + `{"commit_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","change_id":"kppppppppppppppppppppppppppppppp","change_offset":0,"parents":["bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"],"subject":"feat: handle \u001f inside description","author":{"name":"Alice","email":"alice@example.com","timestamp":"2026-12-08T19:00:00+00:00"},"change_short":{"prefix":"k","rest":"ppppppp"},"commit_short":{"prefix":"a","rest":"aaaaaaa"},"local_bookmarks":[{"name":"main","target":["aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"],"conflict":false,"present":true,"tracked":false,"synced":true,"ahead_count":null}],"remote_bookmarks":[{"name":"main","remote":"origin","target":["aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"],"tracking_target":["aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"],"conflict":false,"present":true,"tracked":true,"synced":true,"ahead_count":0}],"tags":[{"name":"v0.1.0","target":["aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"]}],"working_copies":["ws1","ws2"],"empty":false,"conflict":false,"immutable":false,"wc":true,"divergent":true,"hidden":false}`,
		`~  (elided revisions)`,
		`│ ○  ` + "\x1f" + `{"commit_id":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","change_id":"kppppppppppppppppppppppppppppppp","change_offset":1,"parents":["0000000000000000000000000000000000000000"],"subject":"older divergent copy","author":{"name":"Bob","email":"bob@example.com","timestamp":"2026-12-08T18:00:00+00:00"},"change_short":{"prefix":"k","rest":"ppppppp"},"commit_short":{"prefix":"b","rest":"bbbbbbb"},"local_bookmarks":[],"remote_bookmarks":[],"tags":[],"working_copies":[],"empty":true,"conflict":true,"immutable":false,"wc":false,"divergent":true,"hidden":false}`,
		`├─╯`,
		`◆  ` + "\x1f" + `{"commit_id":"0000000000000000000000000000000000000000","change_id":"zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz","change_offset":null,"parents":[],"subject":"","author":{"name":"","email":"","timestamp":"1970-01-01T00:00:00+00:00"},"change_short":{"prefix":"z","rest":"zzzzzzz"},"commit_short":{"prefix":"0","rest":"0000000"},"local_bookmarks":[],"remote_bookmarks":[],"tags":[],"working_copies":[],"empty":true,"conflict":false,"immutable":true,"wc":false,"divergent":false,"hidden":false}`,
	}, "\n") + "\n"

	rows, err := jj.ParseLog([]byte(input))
	if err != nil {
		t.Fatalf("ParseLog failed: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("len(rows) = %d, want 3", len(rows))
	}

	r0 := rows[0]
	if r0.Key() != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("r0.Key() = %q, want CommitID", r0.Key())
	}
	if r0.Graph != "@  " {
		t.Fatalf("r0.Graph = %q, want %q", r0.Graph, "@  ")
	}
	if len(r0.Below) != 1 || r0.Below[0] != "~  (elided revisions)" {
		t.Fatalf("r0.Below = %#v, want [\"~  (elided revisions)\"]", r0.Below)
	}
	if r0.Subject != "feat: handle \x1f inside description" {
		t.Fatalf("r0.Subject = %q, want embedded \\x1f preserved", r0.Subject)
	}
	if !r0.Divergent || r0.ChangeOffset == nil || *r0.ChangeOffset != 0 {
		t.Fatalf("r0 divergence mismatch: Divergent=%v ChangeOffset=%v", r0.Divergent, r0.ChangeOffset)
	}
	if len(r0.WorkingCopies) != 2 || r0.WorkingCopies[0] != "ws1" || r0.WorkingCopies[1] != "ws2" {
		t.Fatalf("r0.WorkingCopies = %#v, want [\"ws1\", \"ws2\"]", r0.WorkingCopies)
	}
	if !r0.WC || r0.Empty || r0.Conflict || r0.Immutable || r0.Hidden {
		t.Fatalf("r0 flags unexpected: %+v", r0.CommitNode)
	}
	if len(r0.LocalBookmarks) != 1 || r0.LocalBookmarks[0].Name != "main" {
		t.Fatalf("r0.LocalBookmarks = %#v", r0.LocalBookmarks)
	}
	if len(r0.RemoteBookmarks) != 1 || r0.RemoteBookmarks[0].AheadCount == nil || *r0.RemoteBookmarks[0].AheadCount != 0 {
		t.Fatalf("r0.RemoteBookmarks = %#v", r0.RemoteBookmarks)
	}
	if len(r0.Tags) != 1 || r0.Tags[0].Name != "v0.1.0" {
		t.Fatalf("r0.Tags = %#v", r0.Tags)
	}

	r1 := rows[1]
	if r1.Key() != "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" {
		t.Fatalf("r1.Key() = %q", r1.Key())
	}
	if r1.Graph != "│ ○  " {
		t.Fatalf("r1.Graph = %q, want %q", r1.Graph, "│ ○  ")
	}
	if len(r1.Below) != 1 || r1.Below[0] != "├─╯" {
		t.Fatalf("r1.Below = %#v, want [\"├─╯\"]", r1.Below)
	}
	if r1.ChangeOffset == nil || *r1.ChangeOffset != 1 {
		t.Fatalf("r1.ChangeOffset = %v, want 1", r1.ChangeOffset)
	}
	if !r1.Empty || !r1.Conflict || !r1.Divergent {
		t.Fatalf("r1 flags unexpected: %+v", r1.CommitNode)
	}

	r2 := rows[2]
	if r2.Key() != "0000000000000000000000000000000000000000" {
		t.Fatalf("r2.Key() = %q", r2.Key())
	}
	if r2.ChangeOffset != nil {
		t.Fatalf("r2.ChangeOffset = %v, want nil", *r2.ChangeOffset)
	}
	if !r2.Immutable || !r2.Empty || len(r2.Below) != 0 {
		t.Fatalf("r2 unexpected: %+v", r2)
	}
}

func TestParseLog_NoGraphNDJSONAndErrors(t *testing.T) {
	t.Run("no_graph_ndjson_with_crlf", func(t *testing.T) {
		ndjson := "{\"commit_id\":\"1111\",\"change_id\":\"aaaa\",\"change_offset\":null,\"parents\":[],\"subject\":\"one\"}\r\n" +
			"{\"commit_id\":\"2222\",\"change_id\":\"bbbb\",\"change_offset\":0,\"parents\":[\"1111\"],\"subject\":\"two\",\"divergent\":true}\r\n"
		rows, err := jj.ParseLog([]byte(ndjson))
		if err != nil {
			t.Fatalf("ParseLog NDJSON failed: %v", err)
		}
		if len(rows) != 2 {
			t.Fatalf("len(rows) = %d, want 2", len(rows))
		}
		if rows[0].Graph != "" || rows[0].Key() != "1111" || rows[1].Key() != "2222" {
			t.Fatalf("unexpected NDJSON rows: %+v", rows)
		}
	})

	t.Run("empty_output", func(t *testing.T) {
		rows, err := jj.ParseLog([]byte("  \r\n\n"))
		if err != nil {
			t.Fatalf("ParseLog empty failed: %v", err)
		}
		if len(rows) != 0 {
			t.Fatalf("len(rows) = %d, want 0", len(rows))
		}
	})

	t.Run("parse_log_line_variants", func(t *testing.T) {
		row, err := jj.ParseLogLine([]byte("○  \x1f{\"commit_id\":\"abc\",\"change_id\":\"xyz\",\"subject\":\"hi\"}\r\n"))
		if err != nil {
			t.Fatalf("ParseLogLine failed: %v", err)
		}
		if row.Graph != "○  " || row.Key() != "abc" || row.Subject != "hi" {
			t.Fatalf("unexpected row: %+v", row)
		}

		row2, err := jj.ParseLogLine([]byte(`{"commit_id":"def","change_id":"uvw"}`))
		if err != nil {
			t.Fatalf("ParseLogLine pure NDJSON failed: %v", err)
		}
		if row2.Graph != "" || row2.Key() != "def" {
			t.Fatalf("unexpected row2: %+v", row2)
		}

		for _, bad := range [][]byte{
			[]byte(""),
			[]byte("├─╯"),
			[]byte("@  \x1f{bad json"),
			[]byte(`{"change_id":"missing-commit-id"}`),
			[]byte(`{"commit_id":"abc"} trailing`),
		} {
			if _, err := jj.ParseLogLine(bad); err == nil {
				t.Fatalf("ParseLogLine(%q) unexpectedly succeeded", string(bad))
			}
		}
	})

	t.Run("invalid_log_outputs", func(t *testing.T) {
		for _, bad := range []string{
			"unexpected leading line without delimiter\n",
			"@  \x1fnot-json\n",
		} {
			if _, err := jj.ParseLog([]byte(bad)); err == nil {
				t.Fatalf("ParseLog(%q) unexpectedly succeeded", bad)
			}
		}
	})
}

func TestParseDetails_AndConflictOriginHelpers(t *testing.T) {
	originNode := jj.CommitNode{CommitID: "111", Conflict: true, ParentsConflict: false}
	if !originNode.IsOriginConflict() || originNode.IsInheritedConflict() || originNode.IsRoot() {
		t.Fatalf("unexpected origin node classification: %+v", originNode)
	}
	inheritedNode := jj.CommitNode{CommitID: "222", Conflict: true, ParentsConflict: true}
	if inheritedNode.IsOriginConflict() || !inheritedNode.IsInheritedConflict() {
		t.Fatalf("unexpected inherited node classification: %+v", inheritedNode)
	}
	rootNode := jj.CommitNode{CommitID: jj.RootCommitID}
	if !rootNode.IsRoot() {
		t.Fatalf("expected RootCommitID node IsRoot=true")
	}

	detailsJSON := `{"commit_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","change_id":"kppppppppppppppppppppppppppppppp","change_offset":null,"parents":["bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"],"subject":"first line","description":"first line\n\nsecond paragraph\nJJ: keep literal","author":{"name":"Alice","email":"alice@example.com","timestamp":"2026-12-08T19:00:00+00:00"},"committer":{"name":"Alice","email":"alice@example.com","timestamp":"2026-12-08T19:01:00+00:00"},"signature":{"status":"good","key":"ABC123","display":"Alice <alice@example.com>"},"change_short":{"prefix":"k","rest":"ppppppp"},"commit_short":{"prefix":"a","rest":"aaaaaaa"},"local_bookmarks":[],"remote_bookmarks":[],"tags":[],"working_copies":["default"],"empty":false,"conflict":true,"immutable":false,"wc":true,"divergent":false,"hidden":false,"root":false,"parents_conflict":true,"mine":true}` + "\n"
	d, err := jj.ParseDetails([]byte(detailsJSON))
	if err != nil {
		t.Fatalf("ParseDetails failed: %v", err)
	}
	if d.Signature == nil || d.Signature.Status != "good" || d.Signature.Key != "ABC123" {
		t.Fatalf("unexpected Signature: %#v", d.Signature)
	}
	if d.Description != "first line\n\nsecond paragraph\nJJ: keep literal" {
		t.Fatalf("unexpected Description: %q", d.Description)
	}
	if !d.Mine || !d.IsInheritedConflict() || d.IsOriginConflict() || d.IsRoot() {
		t.Fatalf("unexpected CommitDetails flags: %+v", d)
	}

	noSigJSON := `{"commit_id":"0000000000000000000000000000000000000000","change_id":"zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz","parents":[],"subject":"","description":"","author":{"name":"","email":"","timestamp":"1970-01-01T00:00:00+00:00"},"committer":{"name":"","email":"","timestamp":"1970-01-01T00:00:00+00:00"},"signature":null,"root":true,"immutable":true}` + "\n"
	dRoot, err := jj.ParseDetails([]byte(noSigJSON))
	if err != nil {
		t.Fatalf("ParseDetails root failed: %v", err)
	}
	if dRoot.Signature != nil || !dRoot.IsRoot() {
		t.Fatalf("unexpected root details: %+v", dRoot)
	}

	if _, err := jj.ParseDetails([]byte("  \n")); err == nil {
		t.Fatal("expected ParseDetails empty output error")
	}
	if _, err := jj.ParseDetails([]byte("{bad")); err == nil {
		t.Fatal("expected ParseDetails bad JSON error")
	}
}
