package jj_test

import (
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func TestParseDiffFiles(t *testing.T) {
	input := "" +
		`{"path":"bin/run.sh","status":"added","source_path":"bin/run.sh","conflict":false,"conflict_side_count":1,"file_type":"file","executable":true}` + "\n" +
		`{"path":"old/dead.txt","status":"removed","source_path":"old/dead.txt","conflict":false,"conflict_side_count":1,"file_type":"file","executable":false}` + "\n" +
		`{"path":"README.md","status":"modified","source_path":"README.md","conflict":false,"conflict_side_count":1,"file_type":"file","executable":false}` + "\r\n" +
		`{"path":"new/name.go","status":"renamed","source_path":"old/name.go","conflict":false,"conflict_side_count":1,"file_type":"file","executable":false}` + "\n" +
		`{"path":"merge.txt","status":"modified","source_path":"merge.txt","conflict":true,"conflict_side_count":3,"file_type":"conflict","executable":false}` + "\n" +
		`{"path":"link","status":"added","source_path":"link","conflict":false,"conflict_side_count":1,"file_type":"symlink","executable":false}` + "\n" +
		`{"path":"copy/dest.go","status":"copied","source_path":"copy/src.go","conflict":false,"conflict_side_count":1,"file_type":"file","executable":false}` + "\n"

	got, err := jj.ParseDiffFiles([]byte(input))
	if err != nil {
		t.Fatalf("ParseDiffFiles failed: %v", err)
	}
	if len(got) != 7 {
		t.Fatalf("len(got) = %d, want 7", len(got))
	}

	if got[0].Path != "bin/run.sh" || got[0].Status != "added" || !got[0].Executable || got[0].FileType != "file" {
		t.Fatalf("added executable mismatch: %+v", got[0])
	}
	if got[1].Path != "old/dead.txt" || got[1].Status != "removed" {
		t.Fatalf("removed mismatch: %+v", got[1])
	}
	if got[2].Path != "README.md" || got[2].Status != "modified" {
		t.Fatalf("modified mismatch: %+v", got[2])
	}
	if got[3].Path != "new/name.go" || got[3].Status != "renamed" || got[3].SourcePath != "old/name.go" || got[3].SourcePath == got[3].Path {
		t.Fatalf("renamed mismatch: %+v", got[3])
	}
	if got[4].Path != "merge.txt" || !got[4].Conflict || got[4].ConflictSides != 3 || got[4].FileType != "conflict" {
		t.Fatalf("3-way conflict mismatch: %+v", got[4])
	}
	if got[5].Path != "link" || got[5].FileType != "symlink" {
		t.Fatalf("symlink mismatch: %+v", got[5])
	}
	if got[6].Path != "copy/dest.go" || got[6].Status != "copied" || got[6].SourcePath != "copy/src.go" {
		t.Fatalf("copied mismatch: %+v", got[6])
	}
}

func TestParseDiffFiles_EmptyAndErrors(t *testing.T) {
	got, err := jj.ParseDiffFiles([]byte(" \n"))
	if err != nil {
		t.Fatalf("ParseDiffFiles empty failed: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("len(got) = %d, want 0", len(got))
	}

	for _, bad := range []string{
		"invalid json\n",
		`{"status":"added"}` + "\n",
	} {
		if _, err := jj.ParseDiffFiles([]byte(bad)); err == nil {
			t.Fatalf("ParseDiffFiles(%q) unexpectedly succeeded", bad)
		}
	}
}
