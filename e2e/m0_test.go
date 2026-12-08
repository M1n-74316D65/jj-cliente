package e2e_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/bridge"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func TestE2E_M0Foundations(t *testing.T) {
	jjBin, gitBin := requireJJAndGit(t)

	ver, err := jj.CheckBinaryVersion(t.Context(), jjBin)
	if err != nil {
		t.Fatalf("CheckBinaryVersion(%q): %v", jjBin, err)
	}
	if !ver.AtLeast(jj.MinVersion) {
		t.Fatalf("jj version %s below minimum %s", ver, jj.MinVersion)
	}

	tmp := canonicalTestPath(t, t.TempDir())
	_, xdgDir, _ := setupIsolatedJJEnv(t, tmp)
	userCfgRoot := filepath.Join(xdgDir, "jj")

	repoDir := filepath.Join(tmp, "repo")
	ws2Dir := filepath.Join(tmp, "ws2")
	remoteDir := filepath.Join(tmp, "remote.git")
	mustMkdirAll(t, repoDir)
	mustMkdirAll(t, remoteDir)

	// Initialize bare remote and colocated repo with a seed Git commit.
	runGit(t, gitBin, remoteDir, "init", "--bare")
	runGit(t, gitBin, repoDir, "init")
	runGit(t, gitBin, repoDir, "config", "user.name", "Alice")
	runGit(t, gitBin, repoDir, "config", "user.email", "alice@example.com")
	mustWriteFile(t, filepath.Join(repoDir, "seed.txt"), "seed\n")
	runGit(t, gitBin, repoDir, "add", "seed.txt")
	runGit(t, gitBin, repoDir, "commit", "-m", "seed commit")

	initColocatedJJ(t, jjBin, repoDir)

	r := &jj.ExecRunner{
		Bin:    jjBin,
		Repo:   repoDir,
		GitBin: gitBin,
	}
	mustWrite := func(runner *jj.ExecRunner, args ...string) jj.Result {
		t.Helper()
		res, err := runner.Write(t.Context(), args...)
		if err != nil {
			t.Fatalf("jj write %v failed: %v\nstderr=%s", args, err, res.Stderr)
		}
		return res
	}
	mustRead := func(runner *jj.ExecRunner, args ...string) jj.Result {
		t.Helper()
		res, err := runner.Read(t.Context(), args...)
		if err != nil {
			t.Fatalf("jj read %v failed: %v\nstderr=%s", args, err, res.Stderr)
		}
		return res
	}

	mustWrite(r, "git", "remote", "add", "origin", remoteDir)

	// Base commit with description so push --dry-run succeeds cleanly.
	mustWrite(r, "new", "root()", "-m", "base")
	mustWriteFile(t, filepath.Join(repoDir, "base.txt"), "base\n")
	mustWrite(r, "status")
	baseCommit := strings.TrimSpace(string(mustRead(r, "log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	// Two branches for a conflicted 2-commit merge.
	mustWrite(r, "new", baseCommit, "-m", "side A")
	mustWriteFile(t, filepath.Join(repoDir, "conflict.txt"), "side A content\n")
	mustWrite(r, "status")
	sideACommit := strings.TrimSpace(string(mustRead(r, "log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	mustWrite(r, "new", baseCommit, "-m", "side B")
	mustWriteFile(t, filepath.Join(repoDir, "conflict.txt"), "side B content\n")
	mustWrite(r, "status")
	sideBCommit := strings.TrimSpace(string(mustRead(r, "log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	mustWrite(r, "new", sideACommit, sideBCommit, "-m", "merge conflict")
	mergeCommit := strings.TrimSpace(string(mustRead(r, "log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	// Pushable bookmark with described ancestry.
	mustWrite(r, "bookmark", "create", "push_bm", "-r", sideACommit)

	// Conflicted add/delete bookmark so BookmarkRef.Target has nil + non-nil sides.
	mustWrite(r, "bookmark", "create", "conf_bm", "-r", sideACommit)
	bmOp := strings.TrimSpace(string(mustRead(r, "op", "log", "--no-graph", "-n", "1", "-T", "id").Stdout))
	mustWrite(r, "bookmark", "set", "conf_bm", "-r", sideBCommit, "--allow-backwards")
	runRawJJ(t, jjBin, repoDir, "--at-op", bmOp, "bookmark", "delete", "conf_bm")

	// Divergent change across concurrent ops.
	mustWrite(r, "new", baseCommit, "-m", "div-init")
	divOp := strings.TrimSpace(string(mustRead(r, "op", "log", "--no-graph", "-n", "1", "-T", "id").Stdout))
	divChange := strings.TrimSpace(string(mustRead(r, "log", "--no-graph", "-r", "@", "-T", "change_id").Stdout))
	mustWrite(r, "describe", "-m", "div-branch-a")

	// Secondary workspace pointing at mergeCommit alongside primary workspace.
	mustWrite(r, "workspace", "add", ws2Dir, "--name", "ws2")
	rWS2 := &jj.ExecRunner{Bin: jjBin, Repo: ws2Dir, GitBin: gitBin}
	mustWrite(rWS2, "edit", mergeCommit)
	mustWrite(r, "edit", mergeCommit)

	// Trigger divergence on divChange from divOp.
	runRawJJ(t, jjBin, repoDir, "--at-op", divOp, "describe", "-m", "div-branch-b")
	mustWrite(r, "status")

	// 1. Verify ResolveWorkspace from primary repo and nested subdir of secondary workspace.
	wsPrimary, err := jj.ResolveWorkspace(repoDir)
	if err != nil {
		t.Fatalf("ResolveWorkspace(primary): %v", err)
	}
	wantRepoDir := filepath.Join(repoDir, ".jj", "repo")
	wantGitDir := filepath.Join(repoDir, ".git")
	if wsPrimary.WorkspaceRoot != repoDir || wsPrimary.RepoDir != wantRepoDir || wsPrimary.IsSecondary || !wsPrimary.Colocated || wsPrimary.GitDir != wantGitDir {
		t.Fatalf("unexpected primary WorkspaceLayout: %#v", wsPrimary)
	}

	ws2Nested := filepath.Join(ws2Dir, "deep", "sub")
	mustMkdirAll(t, ws2Nested)
	wsSecondary, err := jj.ResolveWorkspace(ws2Nested)
	if err != nil {
		t.Fatalf("ResolveWorkspace(secondary nested): %v", err)
	}
	if wsSecondary.WorkspaceRoot != ws2Dir || wsSecondary.RepoDir != wantRepoDir || !wsSecondary.IsSecondary {
		t.Fatalf("unexpected secondary WorkspaceLayout: %#v (want root=%q repo=%q secondary=true)", wsSecondary, ws2Dir, wantRepoDir)
	}

	// 2. Verify ScanRepoTrust catches injected .jj/repo/config.toml & .git/config overrides.
	cleanReport, err := jj.ScanRepoTrust(wsPrimary, userCfgRoot)
	if err != nil {
		t.Fatalf("ScanRepoTrust(clean): %v", err)
	}
	if cleanReport.RequiresPrompt() {
		t.Fatalf("expected clean repo trust report, got findings: %#v", cleanReport.Findings)
	}

	repoCfgPath := filepath.Join(wantRepoDir, "config.toml")
	origRepoCfg, repoCfgErr := os.ReadFile(repoCfgPath)
	mustWriteFile(t, repoCfgPath, "fsmonitor.backend = \"watchman\"\n")
	for _, ws := range []jj.WorkspaceLayout{wsPrimary, wsSecondary} {
		rep, err := jj.ScanRepoTrust(ws, userCfgRoot)
		if err != nil {
			t.Fatalf("ScanRepoTrust(injected .jj/repo/config.toml): %v", err)
		}
		if !rep.RequiresPrompt() {
			t.Fatalf("expected ScanRepoTrust to catch fsmonitor.backend for %#v", ws)
		}
		found := false
		for _, f := range rep.Findings {
			if f.Key == "fsmonitor.backend" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected fsmonitor.backend finding, got %#v", rep.Findings)
		}
	}
	if repoCfgErr == nil {
		mustWriteFile(t, repoCfgPath, string(origRepoCfg))
	} else if err := os.Remove(repoCfgPath); err != nil {
		t.Fatalf("cleanup %s: %v", repoCfgPath, err)
	}

	gitCfgPath := filepath.Join(wantGitDir, "config")
	origGitCfg, err := os.ReadFile(gitCfgPath)
	if err != nil {
		t.Fatalf("read %s: %v", gitCfgPath, err)
	}
	mustWriteFile(t, gitCfgPath, string(origGitCfg)+"\n[core]\n\tsshCommand = evil-ssh\n")
	for _, ws := range []jj.WorkspaceLayout{wsPrimary, wsSecondary} {
		gitRep, err := jj.ScanRepoTrust(ws, userCfgRoot)
		if err != nil {
			t.Fatalf("ScanRepoTrust(injected .git/config): %v", err)
		}
		if !gitRep.RequiresPrompt() {
			t.Fatalf("expected ScanRepoTrust to catch core.sshCommand for %#v", ws)
		}
		foundSSH := false
		for _, f := range gitRep.Findings {
			if f.Key == "core.sshCommand" {
				foundSSH = true
				break
			}
		}
		if !foundSSH {
			t.Fatalf("expected core.sshCommand finding, got %#v", gitRep.Findings)
		}
	}
	mustWriteFile(t, gitCfgPath, string(origGitCfg))

	// 3. Verify ExecRunner + ListTemplate + ParseLog + ParseBookmarks + push --dry-run stderr.
	logRes := mustRead(r, "log", "-r", "all()", "-T", jj.ListTemplate(ver))
	rows, err := jj.ParseLog(logRes.Stdout)
	if err != nil {
		t.Fatalf("ParseLog: %v\nraw:\n%s", err, logRes.Stdout)
	}

	var foundMerge bool
	var divOffsets []int
	for _, row := range rows {
		if row.CommitID == mergeCommit {
			foundMerge = true
			if !row.Conflict {
				t.Fatalf("merge commit %s expected Conflict=true", mergeCommit)
			}
			if !row.WC {
				t.Fatalf("merge commit %s expected WC=true", mergeCommit)
			}
			if !slices.Contains(row.WorkingCopies, "default") || !slices.Contains(row.WorkingCopies, "ws2") {
				t.Fatalf("merge commit WorkingCopies = %#v, want default & ws2", row.WorkingCopies)
			}
		}
		if row.ChangeID == divChange {
			if !row.Divergent {
				t.Fatalf("divergent row %s expected Divergent=true", row.CommitID)
			}
			if row.ChangeOffset == nil {
				t.Fatalf("divergent row %s expected non-nil ChangeOffset", row.CommitID)
			}
			divOffsets = append(divOffsets, *row.ChangeOffset)
		}
	}
	if !foundMerge {
		t.Fatalf("mergeCommit %s not found in ParseLog output", mergeCommit)
	}
	slices.Sort(divOffsets)
	if !slices.Equal(divOffsets, []int{0, 1}) {
		t.Fatalf("divergent ChangeOffsets = %#v, want [0 1]", divOffsets)
	}

	bmRes := mustRead(r, "bookmark", "list", "-T", jj.BookmarkTemplate(ver))
	bms, err := jj.ParseBookmarks(bmRes.Stdout)
	if err != nil {
		t.Fatalf("ParseBookmarks: %v\nraw:\n%s", err, bmRes.Stdout)
	}
	var foundConfBM bool
	for _, bm := range bms {
		if bm.Name == "conf_bm" && bm.Remote == "" {
			foundConfBM = true
			if !bm.Conflict {
				t.Fatalf("conf_bm expected Conflict=true: %#v", bm)
			}
			hasNil, hasTarget := false, false
			for _, tgt := range bm.Target {
				if tgt == nil {
					hasNil = true
				} else if *tgt == sideBCommit || *tgt == sideACommit {
					hasTarget = true
				}
			}
			if !hasNil || !hasTarget {
				t.Fatalf("conf_bm Target = %#v, expected nil + commit side", bm.Target)
			}
		}
	}
	if !foundConfBM {
		t.Fatalf("conf_bm not found in ParseBookmarks output: %#v", bms)
	}

	pushRes := mustWrite(r, "git", "push", "--dry-run", "--bookmark", "push_bm")
	if !strings.Contains(string(pushRes.Stderr), "push_bm") {
		t.Fatalf("expected push --dry-run exit-0 stderr to mention push_bm, got %q", pushRes.Stderr)
	}

	// 4. Verify jj util snapshot reflects external git commit in colocated repo.
	// Switch primary working copy off the conflicted merge commit first so Git's index is clean.
	mustWrite(r, "new", baseCommit, "-m", "clean base for external git")
	mustWriteFile(t, filepath.Join(repoDir, "external-git.txt"), "from git\n")
	runGit(t, gitBin, repoDir, "add", "external-git.txt")
	runGit(t, gitBin, repoDir, "commit", "-m", "external git commit")
	mustWrite(r, "util", "snapshot")

	extRes := mustRead(r, "log", "--no-graph", "-r", `description(substring:"external git commit")`, "-T", jj.ListTemplate(ver))
	extRows, err := jj.ParseLog(extRes.Stdout)
	if err != nil {
		t.Fatalf("ParseLog after util snapshot: %v", err)
	}
	if len(extRows) != 1 || extRows[0].Subject != "external git commit" || extRows[0].Empty {
		t.Fatalf("unexpected rows after external git commit + util snapshot: %#v", extRows)
	}
}

func TestE2E_SplitAndDiffDump(t *testing.T) {
	jjBin, gitBin := requireJJAndGit(t)

	ver, err := jj.CheckBinaryVersion(t.Context(), jjBin)
	if err != nil {
		t.Fatalf("CheckBinaryVersion: %v", err)
	}

	tmp := canonicalTestPath(t, t.TempDir())
	setupIsolatedJJEnv(t, tmp)

	binDir := filepath.Join(tmp, "bin")
	exeExt := ""
	if runtime.GOOS == "windows" {
		exeExt = ".exe"
	}
	clienteBin := buildModuleBinary(t, "github.com/M1n-74316D65/jj-cliente/cmd/jj-cliente", filepath.Join(binDir, "jj-cliente"+exeExt))
	askpassBin := buildModuleBinary(t, "github.com/M1n-74316D65/jj-cliente/cmd/jj-cliente-askpass", filepath.Join(binDir, "jj-cliente-askpass"+exeExt))

	repoDir := filepath.Join(tmp, "repo")
	mustMkdirAll(t, repoDir)
	initColocatedJJ(t, jjBin, repoDir)

	r := &jj.ExecRunner{Bin: jjBin, Repo: repoDir, GitBin: gitBin}
	mustWrite := func(runner *jj.ExecRunner, args ...string) jj.Result {
		t.Helper()
		res, err := runner.Write(t.Context(), args...)
		if err != nil {
			t.Fatalf("jj write %v failed: %v\nstderr=%s", args, err, res.Stderr)
		}
		return res
	}
	mustRead := func(runner *jj.ExecRunner, args ...string) jj.Result {
		t.Helper()
		res, err := runner.Read(t.Context(), args...)
		if err != nil {
			t.Fatalf("jj read %v failed: %v\nstderr=%s", args, err, res.Stderr)
		}
		return res
	}

	mustWrite(r, "new", "root()", "-m", "base")
	mustWriteFile(t, filepath.Join(repoDir, "shared.txt"), "base\n")
	mustWrite(r, "status")
	baseCommit := strings.TrimSpace(string(mustRead(r, "log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	// Merge commit modifying shared.txt and adding merge.txt for diff-dump check.
	mustWrite(r, "new", baseCommit, "-m", "branch L")
	mustWriteFile(t, filepath.Join(repoDir, "shared.txt"), "left\n")
	mustWrite(r, "status")
	leftCommit := strings.TrimSpace(string(mustRead(r, "log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	mustWrite(r, "new", baseCommit, "-m", "branch R")
	mustWriteFile(t, filepath.Join(repoDir, "shared.txt"), "right\n")
	mustWrite(r, "status")
	rightCommit := strings.TrimSpace(string(mustRead(r, "log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	mustWrite(r, "new", leftCommit, rightCommit, "-m", "merge commit")
	mustWriteFile(t, filepath.Join(repoDir, "shared.txt"), "merged\n")
	mustWriteFile(t, filepath.Join(repoDir, "merge.txt"), "from merge\n")
	mustWrite(r, "status")
	mergeCommit := strings.TrimSpace(string(mustRead(r, "log", "--no-graph", "-r", "@", "-T", "commit_id").Stdout))

	// Split candidate commit with keep.txt and drop.txt.
	mustWrite(r, "new", baseCommit, "-m", "split candidate")
	mustWriteFile(t, filepath.Join(repoDir, "keep.txt"), "keep me\n")
	mustWriteFile(t, filepath.Join(repoDir, "drop.txt"), "move me to second commit\n")
	mustWrite(r, "status")

	// 1. Real jj split --tool jj-cliente (apply keeping only keep.txt).
	t.Run("split_apply_keeping_one_file", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var mu sync.Mutex
		var seenKinds []string
		srv, err := bridge.Listen(ctx, t.TempDir(), func(_ context.Context, req bridge.Request) bridge.Response {
			mu.Lock()
			seenKinds = append(seenKinds, req.Kind)
			mu.Unlock()
			if req.Kind != "diffedit" {
				return bridge.Response{OK: false, Error: "unexpected kind: " + req.Kind}
			}
			if len(req.Args) != 3 {
				return bridge.Response{OK: false, Error: "expected 3 diffedit dir args"}
			}
			outDir := req.Args[2]
			if err := os.Remove(filepath.Join(outDir, "drop.txt")); err != nil {
				return bridge.Response{OK: false, Error: err.Error()}
			}
			return bridge.Response{OK: true}
		})
		if err != nil {
			t.Fatalf("bridge.Listen: %v", err)
		}
		defer srv.Close()

		runner := &jj.ExecRunner{
			Bin:    jjBin,
			Repo:   repoDir,
			GitBin: gitBin,
			ExtraEnv: []string{
				bridge.EnvSock + "=" + srv.Path,
				bridge.EnvToken + "=" + srv.Token,
				bridge.EnvRequestID + "=e2e-split-apply",
			},
		}
		args := append(bridge.ToolConfig(clienteBin), "split", "--tool", "jj-cliente", "-m", "split part 1")
		mustWrite(runner, args...)

		mu.Lock()
		kindsCopy := append([]string(nil), seenKinds...)
		mu.Unlock()
		if !slices.Equal(kindsCopy, []string{"diffedit"}) {
			t.Fatalf("bridge requests = %#v, want [\"diffedit\"]", kindsCopy)
		}

		// Parent (@-) should contain only keep.txt; @ should contain only drop.txt.
		parentFilesOut := mustRead(r, "log", "--no-graph", "-r", "@-", "-T", jj.FilesTemplate(ver)).Stdout
		parentFiles, err := jj.ParseDiffFiles(parentFilesOut)
		if err != nil {
			t.Fatalf("ParseDiffFiles(@-): %v", err)
		}
		if len(parentFiles) != 1 || parentFiles[0].Path != "keep.txt" {
			t.Fatalf("split first commit files = %#v, want only keep.txt", parentFiles)
		}

		wcFilesOut := mustRead(r, "log", "--no-graph", "-r", "@", "-T", jj.FilesTemplate(ver)).Stdout
		wcFiles, err := jj.ParseDiffFiles(wcFilesOut)
		if err != nil {
			t.Fatalf("ParseDiffFiles(@): %v", err)
		}
		if len(wcFiles) != 1 || wcFiles[0].Path != "drop.txt" {
			t.Fatalf("split second commit files = %#v, want only drop.txt", wcFiles)
		}
	})

	// 2. Real jj split --tool jj-cliente cancel preserves opID.
	t.Run("split_cancel_leaves_opID_unchanged", func(t *testing.T) {
		beforeOpID := strings.TrimSpace(string(mustRead(r, "op", "log", "--no-graph", "-n", "1", "-T", "id").Stdout))

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		srv, err := bridge.Listen(ctx, t.TempDir(), func(_ context.Context, req bridge.Request) bridge.Response {
			return bridge.Response{OK: false, Error: "cancelled by user"}
		})
		if err != nil {
			t.Fatalf("bridge.Listen: %v", err)
		}
		defer srv.Close()

		runner := &jj.ExecRunner{
			Bin:    jjBin,
			Repo:   repoDir,
			GitBin: gitBin,
			ExtraEnv: []string{
				bridge.EnvSock + "=" + srv.Path,
				bridge.EnvToken + "=" + srv.Token,
				bridge.EnvRequestID + "=e2e-split-cancel",
			},
		}
		args := append(bridge.ToolConfig(clienteBin), "split", "--tool", "jj-cliente", "-m", "cancelled split")
		if _, err := runner.Write(t.Context(), args...); err == nil {
			t.Fatalf("expected cancelled split to fail")
		}

		afterOpID := strings.TrimSpace(string(mustRead(r, "op", "log", "--no-graph", "-n", "1", "-T", "id").Stdout))
		if afterOpID != beforeOpID {
			t.Fatalf("opID changed on cancelled split: before=%q after=%q", beforeOpID, afterOpID)
		}
	})

	// 3. Real jj diff --tool jj-cliente invokes --jj-tool diff-dump on a merge commit.
	t.Run("diff_tool_diff_dump_on_merge_commit", func(t *testing.T) {
		args := append(bridge.ToolConfig(clienteBin), "diff", "--tool", "jj-cliente", "-r", mergeCommit)
		res := mustRead(r, args...)

		entries, err := bridge.DecodeDiffDump(bytes.NewReader(res.Stdout))
		if err != nil {
			t.Fatalf("DecodeDiffDump: %v", err)
		}
		byPath := make(map[string]bridge.DiffEntry, len(entries))
		for _, e := range entries {
			byPath[e.Path] = e
		}
		if _, bad := byPath["JJ-INSTRUCTIONS"]; bad {
			t.Fatalf("diff-dump unexpectedly included JJ-INSTRUCTIONS")
		}
		shared, ok := byPath["shared.txt"]
		if !ok {
			t.Fatalf("diff-dump missing shared.txt; got %#v", entries)
		}
		if len(shared.LeftData) == 0 || string(shared.RightData) != "merged\n" {
			t.Fatalf("unexpected shared.txt diff-dump entry: left=%q right=%q", shared.LeftData, shared.RightData)
		}
		mergeFile, ok := byPath["merge.txt"]
		if !ok {
			t.Fatalf("diff-dump missing merge.txt; got %#v", entries)
		}
		if mergeFile.LeftData != nil || string(mergeFile.RightData) != "from merge\n" {
			t.Fatalf("unexpected merge.txt diff-dump entry: left=%v right=%q", mergeFile.LeftData, mergeFile.RightData)
		}
	})

	// 4. Companion binary cmd/jj-cliente-askpass returns secret over bridge without leaking to stderr.
	t.Run("askpass_companion_binary", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		srv, err := bridge.Listen(ctx, t.TempDir(), func(_ context.Context, req bridge.Request) bridge.Response {
			if req.Kind != "askpass" {
				return bridge.Response{OK: false, Error: "unexpected kind"}
			}
			return bridge.Response{OK: true, Value: "e2e-askpass-secret"}
		})
		if err != nil {
			t.Fatalf("bridge.Listen: %v", err)
		}
		defer srv.Close()

		out, errOut, exitCode := runCommandWithEnv(t, askpassBin, []string{"Password for 'https://example.com':"}, []string{
			bridge.EnvSock + "=" + srv.Path,
			bridge.EnvToken + "=" + srv.Token,
			bridge.EnvRequestID + "=e2e-askpass-1",
		})
		if exitCode != 0 {
			t.Fatalf("askpass exit=%d stderr=%q", exitCode, errOut)
		}
		if out != "e2e-askpass-secret\n" {
			t.Fatalf("askpass stdout = %q, want %q", out, "e2e-askpass-secret\\n")
		}
		if strings.Contains(errOut, "e2e-askpass-secret") {
			t.Fatalf("secret leaked to stderr: %q", errOut)
		}
	})
}

func TestE2E_WindowsBridgeAndQuoting(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-specific bridge and quoting test")
	}

	jjBin, gitBin := requireJJAndGit(t)
	tmp := canonicalTestPath(t, t.TempDir())
	setupIsolatedJJEnv(t, tmp)

	spacedBinDir := filepath.Join(tmp, "Program Files (Test)", "bin with spaces")
	clienteBin := buildModuleBinary(t, "github.com/M1n-74316D65/jj-cliente/cmd/jj-cliente", filepath.Join(spacedBinDir, "jj-cliente.exe"))

	repoDir := filepath.Join(tmp, "repo with spaces")
	mustMkdirAll(t, repoDir)
	initColocatedJJ(t, jjBin, repoDir)

	r := &jj.ExecRunner{Bin: jjBin, Repo: repoDir, GitBin: gitBin}
	if _, err := r.Write(t.Context(), "new", "root()", "-m", "win split candidate"); err != nil {
		t.Fatalf("jj new: %v", err)
	}
	mustWriteFile(t, filepath.Join(repoDir, "keep.txt"), "keep\n")
	mustWriteFile(t, filepath.Join(repoDir, "drop.txt"), "drop\n")
	if _, err := r.Write(t.Context(), "status"); err != nil {
		t.Fatalf("jj status: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	srv, err := bridge.Listen(ctx, filepath.Join(tmp, "sock dir"), func(_ context.Context, req bridge.Request) bridge.Response {
		if req.Kind != "diffedit" || len(req.Args) != 3 {
			return bridge.Response{OK: false, Error: "bad diffedit request"}
		}
		if err := os.Remove(filepath.Join(req.Args[2], "drop.txt")); err != nil {
			return bridge.Response{OK: false, Error: err.Error()}
		}
		return bridge.Response{OK: true}
	})
	if err != nil {
		t.Fatalf("bridge.Listen: %v", err)
	}
	defer srv.Close()

	winRunner := &jj.ExecRunner{
		Bin:    jjBin,
		Repo:   repoDir,
		GitBin: gitBin,
		ExtraEnv: []string{
			bridge.EnvSock + "=" + srv.Path,
			bridge.EnvToken + "=" + srv.Token,
			bridge.EnvRequestID + "=win-bridge-1",
		},
	}
	splitArgs := append(bridge.ToolConfig(clienteBin), "split", "--tool", "jj-cliente", "-m", "win first")
	if res, err := winRunner.Write(t.Context(), splitArgs...); err != nil {
		t.Fatalf("Windows split via bridge failed: %v\nstderr=%s", err, res.Stderr)
	}

	diffArgs := append(bridge.ToolConfig(clienteBin), "diff", "--tool", "jj-cliente", "-r", "@-")
	diffRes, err := winRunner.Read(t.Context(), diffArgs...)
	if err != nil {
		t.Fatalf("Windows diff --tool diff-dump failed: %v\nstderr=%s", err, diffRes.Stderr)
	}
	entries, err := bridge.DecodeDiffDump(bytes.NewReader(diffRes.Stdout))
	if err != nil {
		t.Fatalf("DecodeDiffDump on Windows: %v", err)
	}
	if len(entries) != 1 || entries[0].Path != "keep.txt" {
		t.Fatalf("unexpected Windows diff-dump entries: %#v", entries)
	}
}
