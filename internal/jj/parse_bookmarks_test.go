package jj_test

import (
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func TestParseBookmarks_ConflictedAndNullTargets(t *testing.T) {
	input := "" +
		`{"name":"conflicted-bm","target":["<h1>","<h2>",null],"conflict":true,"present":true,"tracked":false,"synced":false,"ahead_count":null}` + "\n" +
		`{"name":"empty-str-distinct","target":["<h1>",""],"conflict":true,"present":true,"tracked":false,"synced":false,"ahead_count":null}` + "\n" +
		`{"name":"main","remote":"origin","target":["<r1>"],"tracking_target":["<l1>"],"conflict":false,"present":true,"tracked":true,"synced":false,"ahead_count":2}` + "\n" +
		`{"name":"untracked-bm","remote":"upstream","target":["<u1>"],"conflict":false,"present":true,"tracked":false,"synced":false,"ahead_count":null}` + "\n" +
		`{"name":"deleted-local","target":[null],"conflict":false,"present":false,"tracked":false,"synced":false,"ahead_count":null}` + "\n"

	got, err := jj.ParseBookmarks([]byte(input))
	if err != nil {
		t.Fatalf("ParseBookmarks failed: %v", err)
	}
	if len(got) != 5 {
		t.Fatalf("len(got) = %d, want 5", len(got))
	}

	b0 := got[0]
	if b0.Name != "conflicted-bm" || !b0.Conflict || !b0.Present || b0.AheadCount != nil {
		t.Fatalf("b0 metadata mismatch: %+v", b0)
	}
	if len(b0.Target) != 3 {
		t.Fatalf("len(b0.Target) = %d, want 3", len(b0.Target))
	}
	if b0.Target[0] == nil || *b0.Target[0] != "<h1>" {
		t.Fatalf("b0.Target[0] = %v, want \"<h1>\"", b0.Target[0])
	}
	if b0.Target[1] == nil || *b0.Target[1] != "<h2>" {
		t.Fatalf("b0.Target[1] = %v, want \"<h2>\"", b0.Target[1])
	}
	if b0.Target[2] != nil {
		t.Fatalf("b0.Target[2] = %q, want nil (absent side preserved)", *b0.Target[2])
	}

	b1 := got[1]
	if len(b1.Target) != 2 || b1.Target[1] == nil || *b1.Target[1] != "" {
		t.Fatalf("b1.Target[1] = %v, want non-nil pointer to empty string", b1.Target[1])
	}

	b2 := got[2]
	if b2.Remote != "origin" || !b2.Tracked || b2.Synced {
		t.Fatalf("b2 flags unexpected: %+v", b2)
	}
	if len(b2.TrackingTarget) != 1 || b2.TrackingTarget[0] == nil || *b2.TrackingTarget[0] != "<l1>" {
		t.Fatalf("b2.TrackingTarget = %#v", b2.TrackingTarget)
	}
	if b2.AheadCount == nil || *b2.AheadCount != 2 {
		t.Fatalf("b2.AheadCount = %v, want 2", b2.AheadCount)
	}

	b3 := got[3]
	if b3.Remote != "upstream" || b3.Tracked || b3.AheadCount != nil {
		t.Fatalf("b3 untracked remote mismatch: %+v", b3)
	}

	b4 := got[4]
	if b4.Present || len(b4.Target) != 1 || b4.Target[0] != nil {
		t.Fatalf("b4 deleted-local mismatch: %+v", b4)
	}
}

func TestParseBookmarks_EmptyAndErrors(t *testing.T) {
	got, err := jj.ParseBookmarks([]byte("\n  \r\n"))
	if err != nil {
		t.Fatalf("ParseBookmarks empty failed: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("len(got) = %d, want 0", len(got))
	}

	for _, bad := range []string{
		"{not json}\n",
		`{"remote":"origin"}` + "\n",
	} {
		if _, err := jj.ParseBookmarks([]byte(bad)); err == nil {
			t.Fatalf("ParseBookmarks(%q) unexpectedly succeeded", bad)
		}
	}
}
