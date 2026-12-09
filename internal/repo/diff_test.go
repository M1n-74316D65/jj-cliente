package repo_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/bridge"
	"github.com/M1n-74316D65/jj-cliente/internal/fakejj"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
)

func TestService_LoadRevision_PreFlightAndGating(t *testing.T) {
	commitID := "cccccccccccccccccccccccccccccccccccccccc"
	parentID := "pppppppppppppppppppppppppppppppppppppppp"
	hugeText := strings.Repeat("x", repo.MaxInlineFileBytes+17)

	var fileShowCalls [][]string
	fk := &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			switch {
			case len(args) >= 4 && args[0] == "log" && strings.Contains(args[len(args)-1], `\"description\":`):
				return jj.Result{Stdout: []byte(fmt.Sprintf(`{"commit_id":%q,"change_id":"kppp","parents":[%q],"subject":"mixed","description":"mixed","author":{"name":"Alice","email":"a@b.c","timestamp":"2026-12-08T10:00:00Z"},"committer":{"name":"Alice","email":"a@b.c","timestamp":"2026-12-08T10:00:00Z"},"signature":null}`+"\n", commitID, parentID))}, nil
			case len(args) >= 4 && args[0] == "log" && strings.Contains(args[len(args)-1], `diff.files()`):
				filesNDJSON := strings.Join([]string{
					`{"path":"added.txt","status":"added","source_path":"added.txt","conflict":false,"conflict_side_count":1,"file_type":"file","executable":false}`,
					`{"path":"removed.txt","status":"removed","source_path":"removed.txt","conflict":false,"conflict_side_count":1,"file_type":"file","executable":false}`,
					`{"path":"newname.txt","status":"renamed","source_path":"oldname.txt","conflict":false,"conflict_side_count":1,"file_type":"file","executable":false}`,
					`{"path":"exec.sh","status":"modified","source_path":"exec.sh","conflict":false,"conflict_side_count":1,"file_type":"file","executable":true}`,
					`{"path":"sym.link","status":"added","source_path":"sym.link","conflict":false,"conflict_side_count":1,"file_type":"symlink","executable":false}`,
					`{"path":"bin.dat","status":"added","source_path":"bin.dat","conflict":false,"conflict_side_count":1,"file_type":"file","executable":false}`,
					`{"path":"invalidutf8.txt","status":"modified","source_path":"invalidutf8.txt","conflict":false,"conflict_side_count":1,"file_type":"file","executable":false}`,
					`{"path":"huge.txt","status":"added","source_path":"huge.txt","conflict":false,"conflict_side_count":1,"file_type":"file","executable":false}`,
				}, "\n") + "\n"
				return jj.Result{Stdout: []byte(filesNDJSON)}, nil
			case len(args) >= 3 && args[0] == "diff" && args[1] == "--git":
				diffGit := strings.Join([]string{
					"diff --git a/added.txt b/added.txt",
					"new file mode 100644",
					"index 0000000..1111111",
					"--- /dev/null",
					"+++ b/added.txt",
					"@@ -0,0 +1,1 @@",
					"+hello",
					"diff --git a/removed.txt b/removed.txt",
					"deleted file mode 100644",
					"index 2222222..0000000",
					"--- a/removed.txt",
					"+++ /dev/null",
					"@@ -1,1 +0,0 @@",
					"-bye",
					"diff --git a/oldname.txt b/newname.txt",
					"rename from oldname.txt",
					"rename to newname.txt",
					"--- a/oldname.txt",
					"+++ b/newname.txt",
					"@@ -1,1 +1,1 @@",
					"-old line",
					"+new line",
					"diff --git a/exec.sh b/exec.sh",
					"old mode 100644",
					"new mode 100755",
					"diff --git a/sym.link b/sym.link",
					"new file mode 120000",
					"--- /dev/null",
					"+++ b/sym.link",
					"@@ -0,0 +1,1 @@",
					"+target/file",
					`\ No newline at end of file`,
					"diff --git a/bin.dat b/bin.dat",
					"new file mode 100644",
					"Binary files /dev/null and b/bin.dat differ",
					"diff --git a/invalidutf8.txt b/invalidutf8.txt",
					"--- a/invalidutf8.txt",
					"+++ b/invalidutf8.txt",
					"@@ -1,1 +1,1 @@",
					"-ok",
					"+bad",
					"diff --git a/huge.txt b/huge.txt",
					"new file mode 100644",
					"--- /dev/null",
					"+++ b/huge.txt",
					"@@ -0,0 +1,1 @@",
					"+big",
				}, "\n") + "\n"
				return jj.Result{Stdout: []byte(diffGit)}, nil
			case len(args) >= 4 && args[0] == "file" && args[1] == "show":
				fileShowCalls = append(fileShowCalls, append([]string(nil), args...))
				rev := args[3]
				path := args[len(args)-1]
				switch {
				case rev == commitID && path == jj.FilesetRootFile("added.txt"):
					return jj.Result{Stdout: []byte("hello\n")}, nil
				case rev == parentID && path == jj.FilesetRootFile("removed.txt"):
					return jj.Result{Stdout: []byte("bye\n")}, nil
				case rev == parentID && path == jj.FilesetRootFile("oldname.txt"):
					return jj.Result{Stdout: []byte("old line\n")}, nil
				case rev == commitID && path == jj.FilesetRootFile("newname.txt"):
					return jj.Result{Stdout: []byte("new line\n")}, nil
				case rev == parentID && path == jj.FilesetRootFile("exec.sh"):
					return jj.Result{Stdout: []byte("#!/bin/sh\n")}, nil
				case rev == commitID && path == jj.FilesetRootFile("exec.sh"):
					return jj.Result{Stdout: []byte("#!/bin/sh\n")}, nil
				case rev == parentID && path == jj.FilesetRootFile("invalidutf8.txt"):
					return jj.Result{Stdout: []byte("ok\n")}, nil
				case rev == commitID && path == jj.FilesetRootFile("invalidutf8.txt"):
					return jj.Result{Stdout: []byte{0xff, 0xfe, '\n'}}, nil
				case rev == commitID && path == jj.FilesetRootFile("huge.txt"):
					return jj.Result{Stdout: []byte(hugeText)}, nil
				}
				return jj.Result{}, fmt.Errorf("unexpected file show %v", args)
			case len(args) >= 1 && args[0] == "op":
				return jj.Result{Stdout: []byte("op1\n")}, nil
			}
			return jj.Result{}, fmt.Errorf("unexpected Read(%v)", args)
		},
	}

	svc := repo.NewService(repo.ServiceOptions{
		Version: jj.Version{Major: 0, Minor: 48, Patch: 0},
		Runner:  fk,
	})
	defer svc.Close()

	done := make(chan struct {
		b   repo.RevisionBundle
		err error
	}, 1)
	svc.LoadRevision(commitID, func(_ uint64, b repo.RevisionBundle, err error) {
		done <- struct {
			b   repo.RevisionBundle
			err error
		}{b, err}
	})

	res := <-done
	if res.err != nil {
		t.Fatalf("LoadRevision failed: %v", res.err)
	}
	byPath := make(map[string]repo.FileDiff, len(res.b.Files))
	for _, f := range res.b.Files {
		byPath[f.DisplayPath()] = f
	}

	if byPath["added.txt"].Kind != repo.DiffKindFullText || byPath["added.txt"].NewText != "hello\n" {
		t.Fatalf("added.txt unexpected: %+v", byPath["added.txt"])
	}
	if byPath["removed.txt"].Kind != repo.DiffKindFullText || byPath["removed.txt"].OldText != "bye\n" {
		t.Fatalf("removed.txt unexpected: %+v", byPath["removed.txt"])
	}
	if byPath["newname.txt"].Kind != repo.DiffKindFullText || byPath["newname.txt"].OldText != "old line\n" || byPath["newname.txt"].NewText != "new line\n" {
		t.Fatalf("renamed file unexpected: %+v", byPath["newname.txt"])
	}
	if byPath["exec.sh"].Kind != repo.DiffKindModeOnly {
		t.Fatalf("exec.sh Kind = %v, want DiffKindModeOnly", byPath["exec.sh"].Kind)
	}
	if byPath["sym.link"].Kind != repo.DiffKindSymlink || byPath["sym.link"].SymlinkNew != "target/file" {
		t.Fatalf("sym.link unexpected: %+v", byPath["sym.link"])
	}
	if byPath["bin.dat"].Kind != repo.DiffKindBinary {
		t.Fatalf("bin.dat Kind = %v, want DiffKindBinary", byPath["bin.dat"].Kind)
	}
	if byPath["invalidutf8.txt"].Kind != repo.DiffKindBinary {
		t.Fatalf("invalidutf8.txt Kind = %v, want DiffKindBinary", byPath["invalidutf8.txt"].Kind)
	}
	if byPath["huge.txt"].Kind != repo.DiffKindTooLarge {
		t.Fatalf("huge.txt Kind = %v, want DiffKindTooLarge", byPath["huge.txt"].Kind)
	}

	// Verify symlinks, mode-only, and Binary files never invoked `file show`.
	for _, call := range fileShowCalls {
		p := call[len(call)-1]
		if p == "sym.link" || p == "exec.sh" || p == "bin.dat" {
			t.Fatalf("file show must not be called for %s: %v", p, call)
		}
		if p == "added.txt" && slices.Contains(call, parentID) {
			t.Fatalf("added.txt must not fetch parent version: %v", call)
		}
		if p == "removed.txt" && slices.Contains(call, commitID) {
			t.Fatalf("removed.txt must not fetch deleted commit version: %v", call)
		}
	}

	// Second LoadRevision hits cache with zero extra Runner calls.
	prevCalls := len(fk.RecordedCalls())
	done2 := make(chan struct {
		b   repo.RevisionBundle
		err error
	}, 1)
	svc.LoadRevision(commitID, func(_ uint64, b repo.RevisionBundle, err error) {
		done2 <- struct {
			b   repo.RevisionBundle
			err error
		}{b, err}
	})
	res2 := <-done2
	if res2.err != nil {
		t.Fatalf("cached LoadRevision failed: %v", res2.err)
	}
	if got := len(fk.RecordedCalls()); got != prevCalls {
		t.Fatalf("expected cache hit with zero extra jj calls; calls %d -> %d", prevCalls, got)
	}
}

func TestService_LoadRevision_MergeFallbackAndCompare(t *testing.T) {
	mergeID := "mmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmm"
	fk := &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			switch {
			case args[0] == "log" && strings.Contains(args[len(args)-1], `\"description\":`):
				return jj.Result{Stdout: []byte(fmt.Sprintf(`{"commit_id":%q,"change_id":"kmmm","parents":["p1","p2"],"subject":"merge","description":"merge"}`+"\n", mergeID))}, nil
			case args[0] == "log" && strings.Contains(args[len(args)-1], `diff.files()`):
				return jj.Result{Stdout: []byte(`{"path":"m.txt","status":"modified","source_path":"m.txt","conflict":false,"conflict_side_count":1,"file_type":"file","executable":false}` + "\n")}, nil
			case args[0] == "diff" && args[1] == "--git" && slices.Contains(args, "--from"):
				return jj.Result{Stdout: []byte("diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1,1 +1,1 @@\n-one\n+two\n")}, nil
			case args[0] == "diff" && args[1] == "--git":
				return jj.Result{Stdout: []byte("diff --git a/m.txt b/m.txt\n--- a/m.txt\n+++ b/m.txt\n@@ -1,1 +1,1 @@\n-a\n+b\n")}, nil
			case args[0] == "file":
				return jj.Result{}, fmt.Errorf("file show must NOT run on merge commits in M1: %v", args)
			}
			return jj.Result{}, fmt.Errorf("unexpected Read(%v)", args)
		},
	}

	svc := repo.NewService(repo.ServiceOptions{
		Version: jj.Version{Major: 0, Minor: 48, Patch: 0},
		Runner:  fk,
	})
	defer svc.Close()

	done := make(chan struct {
		b   repo.RevisionBundle
		err error
	}, 1)
	svc.LoadRevision(mergeID, func(_ uint64, b repo.RevisionBundle, err error) {
		done <- struct {
			b   repo.RevisionBundle
			err error
		}{b, err}
	})
	res := <-done
	if res.err != nil {
		t.Fatalf("LoadRevision(merge) failed: %v", res.err)
	}
	b := res.b
	if !b.IsMerge || len(b.Files) != 1 || b.Files[0].Kind != repo.DiffKindPatchOnly {
		t.Fatalf("expected merge DiffKindPatchOnly fallback, got: %+v", b)
	}

	cmpDone := make(chan struct {
		files []repo.FileDiff
		err   error
	}, 1)
	svc.CompareRevisions("p1", "p2", func(_ uint64, files []repo.FileDiff, err error) {
		cmpDone <- struct {
			files []repo.FileDiff
			err   error
		}{files, err}
	})
	cmpRes := <-cmpDone
	if cmpRes.err != nil {
		t.Fatalf("CompareRevisions failed: %v", cmpRes.err)
	}
	cmpFiles := cmpRes.files
	if len(cmpFiles) != 1 || cmpFiles[0].Kind != repo.DiffKindPatchOnly || cmpFiles[0].DisplayPath() != "a.txt" {
		t.Fatalf("unexpected CompareRevisions output: %+v", cmpFiles)
	}

	_ = bytes.Buffer{}
}

func TestService_LoadRevision_MergeFullDiffViaDiffDump(t *testing.T) {
	mergeID := "nnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnn"
	leftText := strings.Join([]string{
		"line 01 header",
		"line 02",
		"line 03",
		"line 04",
		"line 05",
		"line 06 branch base",
		"line 07",
		"line 08",
		"line 09",
		"line 10 footer",
	}, "\n") + "\n"
	rightText := strings.Join([]string{
		"line 01 header",
		"line 02",
		"line 03",
		"line 04",
		"line 05",
		"line 06 resolved A+B",
		"line 07",
		"line 08",
		"line 09",
		"line 10 footer",
	}, "\n") + "\n"

	leftDir := t.TempDir()
	rightDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(leftDir, "m.txt"), []byte(leftText), 0o644); err != nil {
		t.Fatalf("write left: %v", err)
	}
	if err := os.WriteFile(filepath.Join(rightDir, "m.txt"), []byte(rightText), 0o644); err != nil {
		t.Fatalf("write right: %v", err)
	}
	var dumpBuf bytes.Buffer
	if err := bridge.RunDiffDump(leftDir, rightDir, &dumpBuf); err != nil {
		t.Fatalf("RunDiffDump: %v", err)
	}

	fk := &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			switch {
			case slices.Contains(args, "--tool") && slices.Contains(args, "jj-cliente"):
				return jj.Result{Stdout: dumpBuf.Bytes()}, nil
			case args[0] == "log" && strings.Contains(args[len(args)-1], `\"description\":`):
				return jj.Result{Stdout: []byte(fmt.Sprintf(`{"commit_id":%q,"change_id":"knnn","parents":["p1","p2"],"subject":"merge full","description":"merge full"}`+"\n", mergeID))}, nil
			case args[0] == "log" && strings.Contains(args[len(args)-1], `diff.files()`):
				return jj.Result{Stdout: []byte(`{"path":"m.txt","status":"modified","source_path":"m.txt","conflict":false,"conflict_side_count":1,"file_type":"file","executable":false}` + "\n")}, nil
			case args[0] == "diff" && args[1] == "--git":
				return jj.Result{Stdout: []byte("diff --git a/m.txt b/m.txt\n--- a/m.txt\n+++ b/m.txt\n@@ -4,5 +4,5 @@\n line 04\n line 05\n-line 06 branch base\n+line 06 resolved A+B\n line 07\n line 08\n")}, nil
			}
			return jj.Result{}, fmt.Errorf("unexpected Read(%v)", args)
		},
	}

	svc := repo.NewService(repo.ServiceOptions{
		Version:    jj.Version{Major: 0, Minor: 48, Patch: 0},
		Runner:     fk,
		ToolBinary: "/fake/jj-cliente",
	})
	defer svc.Close()

	done := make(chan struct {
		b   repo.RevisionBundle
		err error
	}, 1)
	svc.LoadRevision(mergeID, func(_ uint64, b repo.RevisionBundle, err error) {
		done <- struct {
			b   repo.RevisionBundle
			err error
		}{b, err}
	})
	res := <-done
	if res.err != nil {
		t.Fatalf("LoadRevision(merge) failed: %v", res.err)
	}
	b := res.b
	if !b.IsMerge || len(b.Files) != 1 {
		t.Fatalf("unexpected merge bundle metadata: %+v", b)
	}
	f := b.Files[0]
	if f.Kind != repo.DiffKindFullText {
		t.Fatalf("expected DiffKindFullText for merge file, got %v (reason=%q)", f.Kind, f.Reason)
	}
	if f.OldText != leftText || f.NewText != rightText {
		t.Fatalf("merge full text mismatch:\ngot old=%q want=%q\ngot new=%q want=%q", f.OldText, leftText, f.NewText, rightText)
	}
}
