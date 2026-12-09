package e2e_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

// TestE2E_M2_CLIBatchBuilders validates every M2 argv builder against the real
// jj binary installed on PATH (0.48.0 + latest in CI) so flag/subcommand drift
// fails fast at Task 2.1.
func TestE2E_M2_CLIBatchBuilders(t *testing.T) {
	jjBin, gitBin := requireJJAndGit(t)
	tmp := shortTempDir(t)
	_, _, _ = setupIsolatedJJEnv(t, tmp)

	repoDir := filepath.Join(tmp, "m2cli")
	initColocatedJJ(t, jjBin, repoDir)

	r := &jj.ExecRunner{Bin: jjBin, Repo: repoDir, GitBin: gitBin}
	ctx := t.Context()

	getCommitID := func(rev string) string {
		res, err := r.Read(ctx, "log", "--no-graph", "-r", rev, "-T", "commit_id")
		if err != nil {
			t.Fatalf("getCommitID(%q): %v", rev, err)
		}
		return strings.TrimSpace(string(res.Stdout))
	}

	// 1. DescribeStdinArgs preserves multi-line + literal `JJ:` + CRLF.
	mustWriteFile(t, filepath.Join(repoDir, "a.txt"), "one\n")
	if _, err := r.Write(ctx, jj.SnapshotArgs()...); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	c1Old := getCommitID("@")
	descWant := "first subject\n\nJJ: literal line\r\nthird line\n"
	if _, err := r.WriteStdin(ctx, []byte(descWant), jj.DescribeStdinArgs(c1Old)...); err != nil {
		t.Fatalf("DescribeStdinArgs: %v", err)
	}
	c1 := getCommitID("@")
	detRes, err := r.Read(ctx, jj.DetailsArgs(c1, jj.DetailsTemplate(jj.Version{Major: 0, Minor: 48}))...)
	if err != nil {
		t.Fatalf("DetailsArgs: %v", err)
	}
	det, err := jj.ParseDetails(detRes.Stdout)
	if err != nil {
		t.Fatalf("ParseDetails: %v", err)
	}
	if !strings.Contains(det.Description, "JJ: literal line") || !strings.Contains(det.Description, "third line") {
		t.Fatalf("literal JJ: description lost: %q", det.Description)
	}

	// 2. NewArgs + CommitArgs creates distinct c2 child and moves @ to empty c3.
	if _, err := r.Write(ctx, jj.NewArgs([]string{c1}, nil, nil, "", false)...); err != nil {
		t.Fatalf("NewArgs(c1): %v", err)
	}
	mustWriteFile(t, filepath.Join(repoDir, "b.txt"), "two\n")
	if _, err := r.Write(ctx, jj.CommitArgs("commit via CommitArgs")...); err != nil {
		t.Fatalf("CommitArgs: %v", err)
	}
	c2 := getCommitID("@-")
	c1 = getCommitID("@--")

	// 3. NewArgs (parents, after, before) + EditArgs + RestoreArgs + AbandonArgs + Undo/Redo.
	if _, err := r.Write(ctx, jj.NewArgs([]string{c1, c2}, nil, nil, "merge-new", false)...); err != nil {
		t.Fatalf("NewArgs merge: %v", err)
	}
	mergeID := getCommitID("@")
	if _, err := r.Write(ctx, jj.SimplifyParentsArgs(mergeID)...); err != nil {
		t.Fatalf("SimplifyParentsArgs: %v", err)
	}
	// Refresh c1/c2 after SimplifyParentsArgs rebased descendants.
	c1 = strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--no-graph", "-n", "1", "-r", `description(substring:"first subject")`, "-T", "commit_id"))
	c2 = strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--no-graph", "-n", "1", "-r", `description(substring:"commit via CommitArgs")`, "-T", "commit_id"))

	if _, err := r.Write(ctx, jj.NewArgs(nil, []string{c1}, nil, "after-c1", true)...); err != nil {
		t.Fatalf("NewArgs -A --no-edit: %v", err)
	}
	c2 = strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--no-graph", "-n", "1", "-r", `description(substring:"commit via CommitArgs")`, "-T", "commit_id"))
	if _, err := r.Write(ctx, jj.EditArgs(c2)...); err != nil {
		t.Fatalf("EditArgs: %v", err)
	}
	if _, err := r.Write(ctx, jj.RestoreArgs(c1, c2, "b.txt")...); err != nil {
		t.Fatalf("RestoreArgs: %v", err)
	}
	if _, err := r.Write(ctx, jj.UndoArgs()...); err != nil {
		t.Fatalf("UndoArgs: %v", err)
	}
	if _, err := r.Write(ctx, jj.RedoArgs()...); err != nil {
		t.Fatalf("RedoArgs: %v", err)
	}
	c1 = strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--no-graph", "-n", "1", "-r", `description(substring:"first subject")`, "-T", "commit_id"))
	c2 = strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--no-graph", "-n", "1", "-r", `description(substring:"commit via CommitArgs")`, "-T", "commit_id"))

	// 4. DuplicateArgs, RevertArgs, ParallelizeArgs, RebaseArgs, SquashArgs, InterdiffArgs, ConvergeArgs.
	if _, err := r.Write(ctx, jj.DuplicateArgs([]string{c1}, []string{c2}, nil, nil)...); err != nil {
		t.Fatalf("DuplicateArgs: %v", err)
	}
	// ConvergeArgs is valid on any change_id (even non-divergent -> exit 0).
	c1ChangeID := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--no-graph", "-n", "1", "-r", `description(substring:"first subject")`, "-T", "change_id"))
	if c1ChangeID != "" {
		if _, err := r.Write(ctx, jj.ConvergeArgs(c1ChangeID)...); err != nil {
			t.Fatalf("ConvergeArgs: %v", err)
		}
	}
	dupID := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--no-graph", "-n", "1", "-r", "all() ~ root()", "-T", "commit_id"))
	if _, err := r.Write(ctx, jj.RevertArgs([]string{c2}, []string{dupID}, nil, nil)...); err != nil {
		t.Fatalf("RevertArgs: %v", err)
	}
	if _, err := r.Write(ctx, jj.ParallelizeArgs(c1, c2)...); err != nil {
		t.Fatalf("ParallelizeArgs: %v", err)
	}
	// Refresh IDs after parallelize.
	bID := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--no-graph", "-n", "1", "-r", `description(substring:"commit via CommitArgs")`, "-T", "commit_id"))
	aID := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--no-graph", "-n", "1", "-r", `description(substring:"first subject")`, "-T", "commit_id"))
	if aID != "" && bID != "" {
		if _, err := r.Write(ctx, jj.RebaseArgs(jj.RebaseRevision, []string{bID}, []string{aID}, nil, nil, false)...); err != nil {
			t.Fatalf("RebaseArgs: %v", err)
		}
		if _, err := r.Write(ctx, jj.InterdiffArgs(aID, bID)...); err != nil {
			t.Fatalf("InterdiffArgs: %v", err)
		}
		// Squash b into a keeping destination message.
		aID2 := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--no-graph", "-n", "1", "-r", `description(substring:"first subject")`, "-T", "commit_id"))
		bID2 := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--no-graph", "-n", "1", "-r", `description(substring:"commit via CommitArgs")`, "-T", "commit_id"))
		if aID2 != "" && bID2 != "" {
			if _, err := r.Write(ctx, jj.SquashArgs([]string{bID2}, aID2, "", true, false)...); err != nil {
				t.Fatalf("SquashArgs: %v", err)
			}
		}
	}
	if _, err := r.Write(ctx, jj.AbandonArgs(dupID)...); err != nil && !strings.Contains(err.Error(), "doesn't exist") {
		t.Fatalf("AbandonArgs unexpected err: %v", err)
	}

	// 5. Bookmarks: create, set, move backwards (warns without error), rename, forget, delete.
	targetID := getCommitID("@")
	if _, err := r.Write(ctx, jj.BookmarkCreateArgs(targetID, "bm-main")...); err != nil {
		t.Fatalf("BookmarkCreateArgs: %v", err)
	}
	bmRes, err := r.Write(ctx, jj.BookmarkMoveArgs("", "root()", "bm-main")...)
	if err != nil {
		t.Fatalf("BookmarkMoveArgs backwards: %v", err)
	}
	if len(jj.ClassifyWarnings(string(bmRes.Stderr))) == 0 {
		t.Fatalf("expected WarnBookmarkBackwards in stderr, got %q", string(bmRes.Stderr))
	}
	if _, err := r.Write(ctx, jj.BookmarkSetArgs(targetID, "bm-main")...); err != nil {
		t.Fatalf("BookmarkSetArgs: %v", err)
	}
	if _, err := r.Write(ctx, jj.BookmarkRenameArgs("bm-main", "bm-renamed", false)...); err != nil {
		t.Fatalf("BookmarkRenameArgs: %v", err)
	}
	if _, err := r.Write(ctx, jj.BookmarkListArgs(jj.BookmarkTemplate(jj.Version{Major: 0, Minor: 48}))...); err != nil {
		t.Fatalf("BookmarkListArgs: %v", err)
	}
	if _, err := r.Write(ctx, jj.BookmarkForgetArgs(false, "bm-renamed")...); err != nil {
		t.Fatalf("BookmarkForgetArgs: %v", err)
	}
	if _, err := r.Write(ctx, jj.BookmarkCreateArgs(targetID, "bm-del")...); err != nil {
		t.Fatalf("BookmarkCreateArgs bm-del: %v", err)
	}
	if _, err := r.Write(ctx, jj.BookmarkDeleteArgs("bm-del")...); err != nil {
		t.Fatalf("BookmarkDeleteArgs: %v", err)
	}
}
