package jj_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func TestTemplates_LiveAgainstJJ048(t *testing.T) {
	jjBin, err := exec.LookPath("jj")
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("jj binary required on PATH in CI: %v", err)
		}
		t.Skipf("jj binary not found on PATH: %v", err)
	}
	gitBin, err := exec.LookPath("git")
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("git binary required on PATH in CI: %v", err)
		}
		t.Skipf("git binary not found on PATH: %v", err)
	}

	ver, err := jj.CheckBinaryVersion(t.Context(), jjBin)
	if err != nil {
		t.Fatalf("CheckBinaryVersion failed: %v", err)
	}

	tmp := shortTempDir(t)
	homeDir := filepath.Join(tmp, "home")
	xdgDir := filepath.Join(tmp, "xdg")
	cfgFile := filepath.Join(tmp, "jj-config.toml")
	repoDir := filepath.Join(tmp, "repo")
	ws2Dir := filepath.Join(tmp, "ws2")
	remoteDir := filepath.Join(tmp, "remote.git")
	mustMkdirAll(t, homeDir)
	mustMkdirAll(t, xdgDir)
	mustMkdirAll(t, repoDir)
	mustWriteFile(t, cfgFile, "user.name = \"Alice\"\nuser.email = \"alice@example.com\"\n")

	t.Setenv("HOME", homeDir)
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	t.Setenv("JJ_CONFIG", cfgFile)

	// Start with a real Git commit so imported commits test operation:null in evolog.
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), gitBin, args...)
		cmd.Dir = repoDir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	runGit("init")
	runGit("config", "user.name", "Alice")
	runGit("config", "user.email", "alice@example.com")
	mustWriteFile(t, filepath.Join(repoDir, "seed.txt"), "seed\n")
	runGit("add", "seed.txt")
	runGit("commit", "-m", "imported from git")

	if out, err := exec.CommandContext(t.Context(), jjBin, "git", "init", "--colocate", repoDir).CombinedOutput(); err != nil {
		t.Fatalf("jj git init --colocate failed: %v\n%s", err, out)
	}
	if out, err := exec.CommandContext(t.Context(), gitBin, "init", "--bare", remoteDir).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare failed: %v\n%s", err, out)
	}

	r := &jj.ExecRunner{
		Bin:    jjBin,
		Repo:   repoDir,
		GitBin: gitBin,
	}

	mustWrite := func(args ...string) {
		t.Helper()
		if _, err := r.Write(t.Context(), args...); err != nil {
			t.Fatalf("jj %v failed: %v", args, err)
		}
	}
	mustRead := func(args ...string) jj.Result {
		t.Helper()
		res, err := r.Read(t.Context(), args...)
		if err != nil {
			t.Fatalf("jj read %v failed: %v", args, err)
		}
		return res
	}

	mustWrite("git", "remote", "add", "origin", remoteDir)

	// Base commit with files to modify/remove/rename + create tag.
	mustWrite("new", "root()", "-m", "base")
	mustWriteFile(t, filepath.Join(repoDir, "keep.txt"), "base\n")
	mustWriteFile(t, filepath.Join(repoDir, "remove.txt"), "bye\n")
	mustWriteFile(t, filepath.Join(repoDir, "old.txt"), "rename-content\n")
	mustWrite("status")
	baseCommit := strings.TrimSpace(string(mustRead("log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	// Create git annotated tag on base commit and import it.
	runGit("tag", "-a", "v0.1.0", "-m", "tag v0.1.0", baseCommit)
	mustWrite("git", "import")

	// Three sides for a 3-way conflict + conflicted bookmark.
	mustWrite("new", baseCommit, "-m", "side1")
	mustWriteFile(t, filepath.Join(repoDir, "conflict.txt"), "side1\n")
	mustWrite("status")
	s1 := strings.TrimSpace(string(mustRead("log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	mustWrite("new", baseCommit, "-m", "side2")
	mustWriteFile(t, filepath.Join(repoDir, "conflict.txt"), "side2\n")
	mustWrite("status")
	s2 := strings.TrimSpace(string(mustRead("log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	mustWrite("new", baseCommit, "-m", "side3")
	mustWriteFile(t, filepath.Join(repoDir, "conflict.txt"), "side3\n")
	mustWrite("status")
	s3 := strings.TrimSpace(string(mustRead("log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	mustWrite("new", s1, s2, s3, "-m", "merge3")
	mergeCommit := strings.TrimSpace(string(mustRead("log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	// Commit with rich diff.files(): added executable, removed, modified, renamed, symlink, and restored 3-way conflict.
	mustWrite("new", baseCommit, "-m", "feat: \x1f delimiter\n\nbody line 1\nbody line 2")
	mustWriteFile(t, filepath.Join(repoDir, "keep.txt"), "base\nmodified\n")
	if err := os.Remove(filepath.Join(repoDir, "remove.txt")); err != nil {
		t.Fatalf("remove file: %v", err)
	}
	if err := os.Rename(filepath.Join(repoDir, "old.txt"), filepath.Join(repoDir, "renamed.txt")); err != nil {
		t.Fatalf("rename file: %v", err)
	}
	execPath := filepath.Join(repoDir, "run.sh")
	mustWriteFile(t, execPath, "#!/bin/sh\necho hi\n")
	if runtime.GOOS != "windows" {
		if err := os.Chmod(execPath, 0o755); err != nil {
			t.Fatalf("chmod exec: %v", err)
		}
		if err := os.Symlink("run.sh", filepath.Join(repoDir, "link.txt")); err != nil {
			t.Fatalf("symlink: %v", err)
		}
	}
	mustWrite("restore", "--from", mergeCommit, "root:conflict.txt")
	mustWrite("status")
	richCommit := strings.TrimSpace(string(mustRead("log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))
	richChange := strings.TrimSpace(string(mustRead("log", "--no-graph", "-r", "@", "-T", "change_id").Stdout))

	// Rewritten version for evolog inter_diff check.
	mustWriteFile(t, filepath.Join(repoDir, "extra.txt"), "evolog-extra\n")
	mustWrite("describe", "-m", "feat: \x1f delimiter\n\nbody line 1\nbody line 2")
	richCommit = strings.TrimSpace(string(mustRead("log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	// Bookmarks: tracked remote (`main`), untracked remote (`untracked_only`), conflicted add/delete (`bm_conf`).
	mustWrite("bookmark", "create", "main", "-r", s1)
	mustWrite("git", "push", "--bookmark", "main")
	mustWrite("bookmark", "create", "untracked_only", "-r", s2)
	mustWrite("git", "push", "--bookmark", "untracked_only")
	mustWrite("bookmark", "forget", "untracked_only")

	mustRawJJ := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), jjBin, append([]string{"-R", repoDir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("direct jj %v failed: %v\n%s", args, err, out)
		}
	}

	mustWrite("bookmark", "create", "bm_conf", "-r", s1)
	bmOp := strings.TrimSpace(string(mustRead("op", "log", "--no-graph", "-n", "1", "-T", "id").Stdout))
	mustWrite("bookmark", "set", "bm_conf", "-r", s2, "--allow-backwards")
	mustRawJJ("--at-op", bmOp, "bookmark", "delete", "bm_conf")

	// Create a divergent change by modifying the same change on two concurrent ops.
	mustWrite("new", baseCommit, "-m", "div-init")
	divOp := strings.TrimSpace(string(mustRead("op", "log", "--no-graph", "-n", "1", "-T", "id").Stdout))
	divChange := strings.TrimSpace(string(mustRead("log", "--no-graph", "-r", "@", "-T", "change_id").Stdout))
	mustWrite("describe", "-m", "div-branch-a")

	// Secondary workspace pointing to the same richCommit so WorkingCopies has ["default", "ws2"].
	mustWrite("workspace", "add", ws2Dir, "--name", "ws2")
	rWS2 := &jj.ExecRunner{Bin: jjBin, Repo: ws2Dir, GitBin: gitBin}
	if _, err := rWS2.Write(t.Context(), "edit", richCommit); err != nil {
		t.Fatalf("ws2 edit failed: %v", err)
	}
	mustWrite("edit", richCommit)

	// Mutate divChange at divOp to create genuine divergence (/0 and /1).
	mustRawJJ("--at-op", divOp, "describe", "-m", "div-branch-b")
	mustWrite("status")

	// Re-resolve richCommit after concurrent-op resolution.
	richCommit = strings.TrimSpace(string(mustRead("log", "--no-graph", "-r", "change_id("+richChange+")", "-T", "commit_id").Stdout))

	// 1. ListTemplate (graphed with elided baseCommit + --no-graph + Stream)
	listT := jj.ListTemplate(ver)
	graphedRes := mustRead("log", "-r", "root() | @ | change_id("+divChange+")", "-T", listT)
	rows, err := jj.ParseLog(graphedRes.Stdout)
	if err != nil {
		t.Fatalf("ParseLog(graphed ListTemplate) failed: %v\nstdout:\n%s", err, graphedRes.Stdout)
	}
	if len(rows) != 4 {
		t.Fatalf("expected 4 graphed rows (@, 2 divergent, root), got %d\nstdout:\n%s", len(rows), graphedRes.Stdout)
	}

	var foundRich, foundElided, foundDiv0, foundDiv1 bool
	for _, row := range rows {
		if row.Key() != row.CommitID || row.CommitID == "" {
			t.Fatalf("row.Key() mismatch: %q vs %q", row.Key(), row.CommitID)
		}
		if len(row.Below) > 0 {
			foundElided = true
		}
		if row.ChangeID == richChange {
			foundRich = true
			if row.Subject != "feat: \x1f delimiter" {
				t.Fatalf("rich Subject = %q, want embedded \\x1f", row.Subject)
			}
			if !row.WC {
				t.Fatal("expected richCommit WC=true")
			}
			if len(row.WorkingCopies) != 2 {
				t.Fatalf("expected 2 WorkingCopies on richCommit, got %#v", row.WorkingCopies)
			}
			if !row.Conflict {
				t.Fatal("expected richCommit Conflict=true")
			}
		}
		if row.ChangeID == divChange {
			if !row.Divergent || row.ChangeOffset == nil {
				t.Fatalf("expected divergent divChange with ChangeOffset, got %+v", row.CommitNode)
			}
			if *row.ChangeOffset == 0 {
				foundDiv0 = true
			}
			if *row.ChangeOffset == 1 {
				foundDiv1 = true
			}
		}
	}
	if !foundRich || !foundElided || !foundDiv0 || !foundDiv1 {
		t.Fatalf("missing expected graphed log properties: rich=%v elided=%v div0=%v div1=%v", foundRich, foundElided, foundDiv0, foundDiv1)
	}

	// Verify ListTemplate with --no-graph + Stream + ParseLogLine.
	var streamedRows []jj.LogRow
	if _, err := r.Stream(t.Context(), func(line []byte) error {
		if len(bytes.TrimSpace(line)) == 0 {
			return nil
		}
		row, err := jj.ParseLogLine(line)
		if err != nil {
			return err
		}
		streamedRows = append(streamedRows, *row)
		return nil
	}, "log", "--no-graph", "-r", "all()", "-T", listT); err != nil {
		t.Fatalf("Stream ListTemplate --no-graph failed: %v", err)
	}
	if len(streamedRows) < 4 {
		t.Fatalf("expected >= 4 streamed rows, got %d", len(streamedRows))
	}
	var sawTag, sawRemoteBookmarkOnCommit, sawRoot bool
	for _, row := range streamedRows {
		if row.CommitID == baseCommit {
			for _, tg := range row.Tags {
				if tg.Name == "v0.1.0" && len(tg.Target) == 1 && tg.Target[0] != nil && *tg.Target[0] == baseCommit {
					sawTag = true
				}
			}
		}
		if row.CommitID == s1 {
			for _, rb := range row.RemoteBookmarks {
				if rb.Name == "main" && rb.Remote == "origin" && rb.Tracked && rb.Synced && rb.AheadCount != nil && *rb.AheadCount == 0 {
					sawRemoteBookmarkOnCommit = true
				}
			}
		}
		if row.CommitID == "0000000000000000000000000000000000000000" {
			sawRoot = true
			if !row.Immutable || !row.Empty || row.ChangeOffset != nil || len(row.Parents) != 0 {
				t.Fatalf("root() row unexpected: %+v", row.CommitNode)
			}
		}
	}
	if !sawTag || !sawRemoteBookmarkOnCommit || !sawRoot {
		t.Fatalf("missing streamed checks: tag=%v remoteBm=%v root=%v", sawTag, sawRemoteBookmarkOnCommit, sawRoot)
	}

	// 2. DetailsTemplate (richCommit + root())
	detailsT := jj.DetailsTemplate(ver)
	detailsRes := mustRead("log", "--no-graph", "-r", richCommit, "-T", detailsT)
	var detailsJSON map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(detailsRes.Stdout), &detailsJSON); err != nil {
		t.Fatalf("DetailsTemplate invalid JSON: %v\n%s", err, detailsRes.Stdout)
	}
	if gotDesc, _ := detailsJSON["description"].(string); !strings.Contains(gotDesc, "body line 2") {
		t.Fatalf("DetailsTemplate description missing multiline body: %q", gotDesc)
	}
	if detailsJSON["signature"] != nil {
		t.Fatalf("expected nil signature on unsigned commit, got %#v", detailsJSON["signature"])
	}
	var detailsNode jj.CommitNode
	if err := json.Unmarshal(bytes.TrimSpace(detailsRes.Stdout), &detailsNode); err != nil {
		t.Fatalf("DetailsTemplate CommitNode decode failed: %v", err)
	}
	if !detailsNode.WC || !detailsNode.Conflict || len(detailsNode.WorkingCopies) != 2 {
		t.Fatalf("DetailsTemplate CommitNode mismatch: %+v", detailsNode)
	}
	rootDetails := mustRead("log", "--no-graph", "-r", "root()", "-T", detailsT)
	var rootJSON map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(rootDetails.Stdout), &rootJSON); err != nil {
		t.Fatalf("DetailsTemplate on root() failed: %v\n%s", err, rootDetails.Stdout)
	}
	if isRoot, _ := rootJSON["root"].(bool); !isRoot {
		t.Fatalf("expected root=true on root(), got %#v", rootJSON["root"])
	}

	// 3. FilesTemplate (uses diff.files())
	filesT := jj.FilesTemplate(ver)
	filesRes := mustRead("log", "--no-graph", "-r", richCommit, "-T", filesT)
	diffFiles, err := jj.ParseDiffFiles(filesRes.Stdout)
	if err != nil {
		t.Fatalf("ParseDiffFiles(FilesTemplate) failed: %v\nstdout:\n%s", err, filesRes.Stdout)
	}
	emptyFilesRes := mustRead("log", "--no-graph", "-r", "root()", "-T", filesT)
	emptyFiles, err := jj.ParseDiffFiles(emptyFilesRes.Stdout)
	if err != nil || len(emptyFiles) != 0 {
		t.Fatalf("FilesTemplate on root() = (%+v, %v), want empty", emptyFiles, err)
	}
	byPath := make(map[string]jj.DiffFile, len(diffFiles))
	for _, f := range diffFiles {
		byPath[f.Path] = f
	}
	if f, ok := byPath["keep.txt"]; !ok || f.Status != "modified" {
		t.Fatalf("keep.txt mismatch: %+v (all=%+v)", f, diffFiles)
	}
	if f, ok := byPath["remove.txt"]; !ok || f.Status != "removed" {
		t.Fatalf("remove.txt mismatch: %+v", f)
	}
	if f, ok := byPath["renamed.txt"]; !ok || f.Status != "renamed" || f.SourcePath != "old.txt" {
		t.Fatalf("renamed.txt mismatch: %+v", f)
	}
	if f, ok := byPath["conflict.txt"]; !ok || !f.Conflict || f.ConflictSides != 3 || f.FileType != "conflict" {
		t.Fatalf("conflict.txt mismatch: %+v", f)
	}
	if runtime.GOOS != "windows" {
		if f, ok := byPath["run.sh"]; !ok || f.Status != "added" || !f.Executable {
			t.Fatalf("run.sh mismatch: %+v", f)
		}
		if f, ok := byPath["link.txt"]; !ok || f.FileType != "symlink" {
			t.Fatalf("link.txt mismatch: %+v", f)
		}
	}

	// 4. BookmarkTemplate
	bmT := jj.BookmarkTemplate(ver)
	bmRes := mustRead("bookmark", "list", "--all-remotes", "-T", bmT)
	bookmarks, err := jj.ParseBookmarks(bmRes.Stdout)
	if err != nil {
		t.Fatalf("ParseBookmarks(BookmarkTemplate) failed: %v\nstdout:\n%s", err, bmRes.Stdout)
	}
	var sawTrackedOrigin, sawUntrackedOrigin, sawConflictedNil bool
	for _, bm := range bookmarks {
		if bm.Name == "main" && bm.Remote == "origin" && bm.Tracked && bm.AheadCount != nil {
			sawTrackedOrigin = true
		}
		if bm.Name == "untracked_only" && bm.Remote == "origin" && !bm.Tracked && bm.AheadCount == nil {
			sawUntrackedOrigin = true
		}
		if bm.Name == "bm_conf" && bm.Remote == "" && bm.Conflict {
			for _, tgt := range bm.Target {
				if tgt == nil {
					sawConflictedNil = true
				}
			}
		}
	}
	if !sawTrackedOrigin || !sawUntrackedOrigin || !sawConflictedNil {
		t.Fatalf("BookmarkTemplate missing expected refs: tracked=%v untracked=%v confNil=%v\nbookmarks=%+v",
			sawTrackedOrigin, sawUntrackedOrigin, sawConflictedNil, bookmarks)
	}

	// 5. OpLogTemplate
	opT := jj.OpLogTemplate(ver)
	opRes := mustRead("op", "log", "--no-graph", "-T", opT)
	ops, err := jj.ParseOpLog(opRes.Stdout)
	if err != nil {
		t.Fatalf("ParseOpLog(OpLogTemplate) failed: %v\nstdout:\n%s", err, opRes.Stdout)
	}
	if len(ops) < 3 {
		t.Fatalf("expected >= 3 ops, got %d", len(ops))
	}
	var sawSnapshot, sawNormal bool
	for _, op := range ops {
		if op.ID == "" {
			t.Fatal("empty OpEntry.ID")
		}
		if op.IsSnapshot {
			sawSnapshot = true
		} else if op.WorkspaceName == "default" {
			sawNormal = true
		}
	}
	if !sawSnapshot || !sawNormal {
		t.Fatalf("OpLogTemplate missing snapshot/normal ops: snapshot=%v normal=%v", sawSnapshot, sawNormal)
	}

	// 6. EvologTemplate (on both jj-rewritten commit and imported git commit with operation:null)
	evoT := jj.EvologTemplate(ver)
	evoRich := mustRead("evolog", "--no-graph", "-r", richCommit, "-T", evoT)
	evoEntries, err := jj.ParseEvolog(evoRich.Stdout)
	if err != nil {
		t.Fatalf("ParseEvolog(evoRich) failed: %v\nstdout:\n%s", err, evoRich.Stdout)
	}
	if len(evoEntries) < 2 {
		t.Fatalf("expected >= 2 evolog entries for richCommit, got %d\n%s", len(evoEntries), evoRich.Stdout)
	}
	var sawInterDiff bool
	for _, entry := range evoEntries {
		if strings.Contains(entry.InterDiff, "extra.txt") {
			sawInterDiff = true
		}
	}
	if !sawInterDiff {
		t.Fatalf("expected EvologTemplate inter_diff to mention extra.txt\n%s", evoRich.Stdout)
	}

	evoImported := mustRead("evolog", "--no-graph", "-r", `description(substring:"imported from git")`, "-T", evoT)
	impEntries, err := jj.ParseEvolog(evoImported.Stdout)
	if err != nil {
		t.Fatalf("ParseEvolog(evoImported) failed: %v\n%s", err, evoImported.Stdout)
	}
	if len(impEntries) != 1 {
		t.Fatalf("expected 1 evolog entry for imported git commit, got %d\n%s", len(impEntries), evoImported.Stdout)
	}
	if impEntries[0].Operation != nil {
		t.Fatalf("expected nil operation on imported git commit, got %+v", impEntries[0].Operation)
	}
	if !strings.Contains(impEntries[0].InterDiff, "seed.txt") {
		t.Fatalf("expected inter_diff for imported git commit to include seed.txt, got %q", impEntries[0].InterDiff)
	}
}

func TestTemplates_DeletedLocalTrackedBookmarkAheadCountNil(t *testing.T) {
	jjBin, err := exec.LookPath("jj")
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("jj binary required on PATH in CI: %v", err)
		}
		t.Skipf("jj binary not found on PATH: %v", err)
	}
	gitBin, err := exec.LookPath("git")
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("git binary required on PATH in CI: %v", err)
		}
		t.Skipf("git binary not found on PATH: %v", err)
	}

	ver, err := jj.CheckBinaryVersion(t.Context(), jjBin)
	if err != nil {
		t.Fatalf("CheckBinaryVersion failed: %v", err)
	}

	tmp := shortTempDir(t)
	homeDir := filepath.Join(tmp, "home")
	xdgDir := filepath.Join(tmp, "xdg")
	cfgFile := filepath.Join(tmp, "jj-config.toml")
	repoDir := filepath.Join(tmp, "repo")
	remoteDir := filepath.Join(tmp, "remote.git")
	mustMkdirAll(t, homeDir)
	mustMkdirAll(t, xdgDir)
	mustMkdirAll(t, repoDir)
	mustWriteFile(t, cfgFile, "user.name = \"Alice\"\nuser.email = \"alice@example.com\"\n")

	t.Setenv("HOME", homeDir)
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	t.Setenv("JJ_CONFIG", cfgFile)

	if out, err := exec.CommandContext(t.Context(), gitBin, "init", "--bare", remoteDir).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare failed: %v\n%s", err, out)
	}
	if out, err := exec.CommandContext(t.Context(), jjBin, "git", "init", repoDir).CombinedOutput(); err != nil {
		t.Fatalf("jj git init failed: %v\n%s", err, out)
	}

	r := &jj.ExecRunner{
		Bin:    jjBin,
		Repo:   repoDir,
		GitBin: gitBin,
	}
	mustWrite := func(args ...string) {
		t.Helper()
		if _, err := r.Write(t.Context(), args...); err != nil {
			t.Fatalf("jj %v failed: %v", args, err)
		}
	}
	mustRead := func(args ...string) jj.Result {
		t.Helper()
		res, err := r.Read(t.Context(), args...)
		if err != nil {
			t.Fatalf("jj read %v failed: %v", args, err)
		}
		return res
	}

	mustWrite("git", "remote", "add", "origin", remoteDir)

	// Build a multi-commit chain on top of root() so none()..target would have
	// a non-zero history depth if tracking_ahead_count() runs with a missing local target.
	var targetCommit string
	for i := 1; i <= 4; i++ {
		mustWrite("commit", "-m", "commit-"+string(rune('0'+i)))
		mustWriteFile(t, filepath.Join(repoDir, "f.txt"), string(rune('0'+i))+"\n")
		mustWrite("status")
	}
	targetCommit = strings.TrimSpace(string(mustRead("log", "--no-graph", "-r", "@-", "-T", "commit_id").Stdout))

	mustWrite("bookmark", "create", "foo", "-r", targetCommit)
	mustWrite("git", "push", "--bookmark", "foo")

	// Delete the local bookmark without pushing: foo@origin stays tracked,
	// present() == true, tracking_present() == false.
	mustWrite("bookmark", "delete", "foo")

	// Check BookmarkTemplate output.
	bmRes := mustRead("bookmark", "list", "--all-remotes", "-T", jj.BookmarkTemplate(ver))
	bookmarks, err := jj.ParseBookmarks(bmRes.Stdout)
	if err != nil {
		t.Fatalf("ParseBookmarks failed: %v\nstdout:\n%s", err, bmRes.Stdout)
	}
	var sawDeletedLocalFoo, sawTrackedOriginFoo bool
	for _, bm := range bookmarks {
		if bm.Name == "foo" && bm.Remote == "" {
			sawDeletedLocalFoo = true
			if bm.Present {
				t.Fatalf("expected deleted local foo Present=false, got %+v", bm)
			}
			if bm.AheadCount != nil {
				t.Fatalf("expected deleted local foo AheadCount=nil, got %d", *bm.AheadCount)
			}
		}
		if bm.Name == "foo" && bm.Remote == "origin" {
			sawTrackedOriginFoo = true
			if !bm.Tracked || !bm.Present || bm.Synced {
				t.Fatalf("unexpected foo@origin state: %+v", bm)
			}
			if bm.AheadCount != nil {
				t.Fatalf("BookmarkTemplate foo@origin AheadCount = %d, want nil when local bookmark is deleted", *bm.AheadCount)
			}
		}
	}
	if !sawDeletedLocalFoo || !sawTrackedOriginFoo {
		t.Fatalf("missing expected foo refs: local=%v origin=%v\nbookmarks=%+v", sawDeletedLocalFoo, sawTrackedOriginFoo, bookmarks)
	}

	// Check ListTemplate output (both graphed and --no-graph).
	listT := jj.ListTemplate(ver)
	for _, args := range [][]string{
		{"log", "-r", targetCommit, "-T", listT},
		{"log", "--no-graph", "-r", targetCommit, "-T", listT},
	} {
		logRes := mustRead(args...)
		rows, err := jj.ParseLog(logRes.Stdout)
		if err != nil {
			t.Fatalf("ParseLog(%v) failed: %v\nstdout:\n%s", args, err, logRes.Stdout)
		}
		var foundRemote bool
		for _, row := range rows {
			if row.CommitID != targetCommit {
				continue
			}
			for _, rb := range row.RemoteBookmarks {
				if rb.Name == "foo" && rb.Remote == "origin" {
					foundRemote = true
					if !rb.Tracked || !rb.Present || rb.Synced {
						t.Fatalf("ListTemplate(%v) unexpected foo@origin state: %+v", args, rb)
					}
					if rb.AheadCount != nil {
						t.Fatalf("ListTemplate(%v) foo@origin AheadCount = %d, want nil when local bookmark is deleted", args, *rb.AheadCount)
					}
				}
			}
		}
		if !foundRemote {
			t.Fatalf("ListTemplate(%v) missing foo@origin on commit %s\nstdout:\n%s", args, targetCommit, logRes.Stdout)
		}
	}

	// Check DetailsTemplate output as well since it also embeds commitRefJSONExpr.
	detailsRes := mustRead("log", "--no-graph", "-r", targetCommit, "-T", jj.DetailsTemplate(ver))
	var detailsNode jj.CommitNode
	if err := json.Unmarshal(bytes.TrimSpace(detailsRes.Stdout), &detailsNode); err != nil {
		t.Fatalf("DetailsTemplate invalid JSON: %v\n%s", err, detailsRes.Stdout)
	}
	var foundDetailsRemote bool
	for _, rb := range detailsNode.RemoteBookmarks {
		if rb.Name == "foo" && rb.Remote == "origin" {
			foundDetailsRemote = true
			if !rb.Tracked || !rb.Present || rb.Synced {
				t.Fatalf("DetailsTemplate unexpected foo@origin state: %+v", rb)
			}
			if rb.AheadCount != nil {
				t.Fatalf("DetailsTemplate foo@origin AheadCount = %d, want nil when local bookmark is deleted", *rb.AheadCount)
			}
		}
	}
	if !foundDetailsRemote {
		t.Fatalf("DetailsTemplate missing foo@origin on commit %s\nstdout:\n%s", targetCommit, detailsRes.Stdout)
	}

	// Step 7: AnnotateTemplate live against nested path with multiple hunks.
	mustWrite("new", targetCommit, "-m", "annotate-base")
	mustMkdirAll(t, filepath.Join(repoDir, "sub"))
	mustWriteFile(t, filepath.Join(repoDir, "sub", "ann.txt"), "alpha\nbeta\n")
	mustWrite("status")
	annC1 := strings.TrimSpace(string(mustRead("log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	mustWrite("new", annC1, "-m", "annotate-edit")
	mustWriteFile(t, filepath.Join(repoDir, "sub", "ann.txt"), "alpha\nbeta-edited\ngamma\n")
	mustWrite("status")
	annC2 := strings.TrimSpace(string(mustRead("log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	annRes := mustRead(jj.FileAnnotateArgs(annC2, filepath.Join("sub", "ann.txt"), jj.AnnotateTemplate(ver))...)
	annLines, err := jj.ParseAnnotate(annRes.Stdout)
	if err != nil {
		t.Fatalf("ParseAnnotate failed: %v\nstdout:\n%s", err, annRes.Stdout)
	}
	if len(annLines) != 3 {
		t.Fatalf("len(annLines) = %d, want 3; lines=%+v", len(annLines), annLines)
	}
	if annLines[0].CommitID != annC1 || annLines[0].Content != "alpha" || !annLines[0].FirstLineInHunk || annLines[0].Author.Email != "alice@example.com" {
		t.Fatalf("annLines[0] = %+v, want commit=%s line 1 alpha", annLines[0], annC1)
	}
	if annLines[1].CommitID != annC2 || annLines[1].Content != "beta-edited" || !annLines[1].FirstLineInHunk {
		t.Fatalf("annLines[1] = %+v, want commit=%s first in hunk 2 beta-edited", annLines[1], annC2)
	}
	if annLines[2].CommitID != annC2 || annLines[2].Content != "gamma" || annLines[2].FirstLineInHunk {
		t.Fatalf("annLines[2] = %+v, want commit=%s continuation line gamma", annLines[2], annC2)
	}
	if annLines[0].ChangeShort.Prefix+annLines[0].ChangeShort.Rest == "" {
		t.Fatalf("expected non-empty ChangeShort: %+v", annLines[0].ChangeShort)
	}
}

func TestTemplates_OriginVsInheritedConflictAndRoot(t *testing.T) {
	jjBin, err := exec.LookPath("jj")
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("jj binary required on PATH in CI: %v", err)
		}
		t.Skipf("jj binary not found on PATH: %v", err)
	}
	gitBin, err := exec.LookPath("git")
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("git binary required on PATH in CI: %v", err)
		}
		t.Skipf("git binary not found on PATH: %v", err)
	}

	ver, err := jj.CheckBinaryVersion(t.Context(), jjBin)
	if err != nil {
		t.Fatalf("CheckBinaryVersion failed: %v", err)
	}

	tmp := shortTempDir(t)
	homeDir := filepath.Join(tmp, "home")
	xdgDir := filepath.Join(tmp, "xdg")
	cfgFile := filepath.Join(tmp, "jj-config.toml")
	repoDir := filepath.Join(tmp, "repo")
	mustMkdirAll(t, homeDir)
	mustMkdirAll(t, xdgDir)
	mustMkdirAll(t, repoDir)
	mustWriteFile(t, cfgFile, "user.name = \"Alice\"\nuser.email = \"alice@example.com\"\n")

	t.Setenv("HOME", homeDir)
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	t.Setenv("JJ_CONFIG", cfgFile)

	if out, err := exec.CommandContext(t.Context(), jjBin, "git", "init", repoDir).CombinedOutput(); err != nil {
		t.Fatalf("jj git init failed: %v\n%s", err, out)
	}

	r := &jj.ExecRunner{Bin: jjBin, Repo: repoDir, GitBin: gitBin}
	mustWrite := func(args ...string) {
		t.Helper()
		if _, err := r.Write(t.Context(), args...); err != nil {
			t.Fatalf("jj %v failed: %v", args, err)
		}
	}
	mustRead := func(args ...string) jj.Result {
		t.Helper()
		res, err := r.Read(t.Context(), args...)
		if err != nil {
			t.Fatalf("jj read %v failed: %v", args, err)
		}
		return res
	}

	mustWrite("new", "root()", "-m", "base")
	mustWriteFile(t, filepath.Join(repoDir, "f.txt"), "base\n")
	mustWrite("status")
	baseID := strings.TrimSpace(string(mustRead("log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	mustWrite("new", baseID, "-m", "left")
	mustWriteFile(t, filepath.Join(repoDir, "f.txt"), "left\n")
	mustWrite("status")
	leftID := strings.TrimSpace(string(mustRead("log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	mustWrite("new", baseID, "-m", "right")
	mustWriteFile(t, filepath.Join(repoDir, "f.txt"), "right\n")
	mustWrite("status")
	rightID := strings.TrimSpace(string(mustRead("log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	mustWrite("new", leftID, rightID, "-m", "origin-conflict")
	originID := strings.TrimSpace(string(mustRead("log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	mustWrite("new", originID, "-m", "inherited-conflict")
	inheritedID := strings.TrimSpace(string(mustRead("log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	logRes := mustRead(jj.LogArgs("all()", 0, jj.ListTemplate(ver))...)
	rows, err := jj.ParseLog(logRes.Stdout)
	if err != nil {
		t.Fatalf("ParseLog failed: %v", err)
	}

	byID := make(map[string]jj.LogRow, len(rows))
	for _, row := range rows {
		byID[row.CommitID] = row
	}
	if !byID[jj.RootCommitID].IsRoot() {
		t.Fatalf("expected root() row to have IsRoot()=true: %+v", byID[jj.RootCommitID].CommitNode)
	}
	if !byID[originID].IsOriginConflict() || byID[originID].IsInheritedConflict() {
		t.Fatalf("expected origin-conflict IsOriginConflict=true, got %+v", byID[originID].CommitNode)
	}
	if byID[inheritedID].IsOriginConflict() || !byID[inheritedID].IsInheritedConflict() {
		t.Fatalf("expected inherited-conflict IsInheritedConflict=true, got %+v", byID[inheritedID].CommitNode)
	}

	detRes := mustRead(jj.DetailsArgs(inheritedID, jj.DetailsTemplate(ver))...)
	det, err := jj.ParseDetails(detRes.Stdout)
	if err != nil {
		t.Fatalf("ParseDetails failed: %v", err)
	}
	if !det.IsInheritedConflict() || det.Signature != nil {
		t.Fatalf("unexpected inherited CommitDetails: %+v", det)
	}
}
