package e2e_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/graph"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
)

func mustResolveAndVersion(t *testing.T, jjBin, repoDir string) (jj.WorkspaceLayout, jj.Version) {
	t.Helper()
	layout, err := jj.ResolveWorkspace(repoDir)
	if err != nil {
		t.Fatalf("ResolveWorkspace(%q): %v", repoDir, err)
	}
	ver, err := jj.CheckBinaryVersion(t.Context(), jjBin)
	if err != nil {
		t.Fatalf("CheckBinaryVersion(%q): %v", jjBin, err)
	}
	return layout, ver
}

func streamLogWait(
	t *testing.T,
	svc *repo.Service,
	revset string,
	limit int,
) (rows []jj.LogRow, lay graph.Layout, firstBatchAt time.Time, elapsed time.Duration, err error) {
	t.Helper()
	type batchMsg struct {
		rows  []jj.LogRow
		lay   graph.Layout
		final bool
		err   error
		at    time.Time
	}
	ch := make(chan batchMsg, 16)
	start := time.Now()
	svc.StreamLog(revset, limit, func(_ uint64, r []jj.LogRow, l graph.Layout, final bool, e error) {
		ch <- batchMsg{rows: r, lay: l, final: final, err: e, at: time.Now()}
	})

	deadline := time.After(10 * time.Second)
	for {
		select {
		case msg := <-ch:
			if firstBatchAt.IsZero() {
				firstBatchAt = msg.at
			}
			if msg.final {
				return msg.rows, msg.lay, firstBatchAt, firstBatchAt.Sub(start), msg.err
			}
		case <-deadline:
			t.Fatalf("StreamLog(%q) timed out", revset)
		}
	}
}

func loadRevisionWait(t *testing.T, svc *repo.Service, commitID string) (repo.RevisionBundle, error) {
	t.Helper()
	type revMsg struct {
		b   repo.RevisionBundle
		err error
	}
	ch := make(chan revMsg, 1)
	svc.LoadRevision(commitID, func(_ uint64, b repo.RevisionBundle, e error) {
		ch <- revMsg{b: b, err: e}
	})
	select {
	case msg := <-ch:
		return msg.b, msg.err
	case <-time.After(10 * time.Second):
		t.Fatalf("LoadRevision(%q) timed out", commitID)
		return repo.RevisionBundle{}, nil
	}
}

func TestE2E_M1_FreshRepoAndRoot(t *testing.T) {
	jjBin, gitBin := requireJJAndGit(t)
	tmp := shortTempDir(t)
	_, _, cfgFile := setupIsolatedJJEnv(t, tmp)

	repoDir := filepath.Join(tmp, "fresh")
	cmd := exec.CommandContext(t.Context(), jjBin, "git", "init", repoDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("jj git init failed: %v\n%s", err, out)
	}

	layout, ver := mustResolveAndVersion(t, jjBin, repoDir)
	runner := &jj.ExecRunner{Bin: jjBin, Repo: layout.WorkspaceRoot, GitBin: gitBin}
	svc := repo.NewService(repo.ServiceOptions{
		Layout:         layout,
		Version:        ver,
		Runner:         runner,
		UserConfigRoot: filepath.Dir(cfgFile),
	})
	defer svc.Close()

	rows, lay, _, _, err := streamLogWait(t, svc, "default", 500)
	if err != nil {
		t.Fatalf("StreamLog(default): %v", err)
	}
	if len(rows) < 2 {
		t.Fatalf("expected >=2 rows (@ + root), got %d", len(rows))
	}
	if !rows[0].WC || !rows[0].Empty {
		t.Fatalf("expected first row to be empty @ working copy, got %#v", rows[0])
	}
	if !rows[len(rows)-1].IsRoot() {
		t.Fatalf("expected final row to be root(), got %#v", rows[len(rows)-1])
	}
	if len(lay.Rows) != len(rows) {
		t.Fatalf("graph layout rows=%d != log rows=%d", len(lay.Rows), len(rows))
	}

	bundle, err := loadRevisionWait(t, svc, rows[0].CommitID)
	if err != nil {
		t.Fatalf("LoadRevision(@): %v", err)
	}
	if len(bundle.Files) != 0 {
		t.Fatalf("expected 0 changed files in fresh @, got %d", len(bundle.Files))
	}
}

func TestE2E_M1_SecondaryWorkspaceExternalRefresh(t *testing.T) {
	jjBin, gitBin := requireJJAndGit(t)
	tmp := shortTempDir(t)
	_, _, cfgFile := setupIsolatedJJEnv(t, tmp)

	primary := filepath.Join(tmp, "prim")
	secondary := filepath.Join(tmp, "sec")
	initColocatedJJ(t, jjBin, primary)
	runRawJJ(t, jjBin, primary, "describe", "-m", "initial base")
	runRawJJ(t, jjBin, primary, "workspace", "add", "--name", "sec", secondary)

	layout, ver := mustResolveAndVersion(t, jjBin, secondary)
	if !layout.IsSecondary {
		t.Fatalf("expected secondary workspace layout=true, got %#v", layout)
	}

	changed := make(chan repo.ChangeKind, 16)
	runner := &jj.ExecRunner{Bin: jjBin, Repo: layout.WorkspaceRoot, GitBin: gitBin}
	svc := repo.NewService(repo.ServiceOptions{
		Layout:         layout,
		Version:        ver,
		Runner:         runner,
		UserConfigRoot: filepath.Dir(cfgFile),
		OnRepoChanged: func(kind repo.ChangeKind) {
			changed <- kind
		},
	})
	defer svc.Close()

	if err := svc.StartWatching(); err != nil {
		t.Fatalf("StartWatching: %v", err)
	}
	time.Sleep(150 * time.Millisecond)
	for len(changed) > 0 {
		<-changed
	}

	// External mutation on primary workspace creates a new op head visible in secondary.
	runRawJJ(t, jjBin, primary, "describe", "-r", "@", "-m", "ext update from primary")

	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for OnRepoChanged after external secondary workspace mutation")
	}

	rows, _, _, _, err := streamLogWait(t, svc, "all()", 100)
	if err != nil {
		t.Fatalf("StreamLog after external mutation: %v", err)
	}
	found := false
	for _, r := range rows {
		if strings.Contains(r.Subject, "ext update from primary") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected %q in reloaded log rows: %#v", "ext update from primary", rows)
	}
}

func TestE2E_M1_ColocatedGitExternalMutation(t *testing.T) {
	jjBin, gitBin := requireJJAndGit(t)
	tmp := shortTempDir(t)
	_, _, cfgFile := setupIsolatedJJEnv(t, tmp)

	repoDir := filepath.Join(tmp, "colo")
	initColocatedJJ(t, jjBin, repoDir)
	mustWriteFile(t, filepath.Join(repoDir, "seed.txt"), "seed\n")
	runRawJJ(t, jjBin, repoDir, "describe", "-m", "seed commit")
	runRawJJ(t, jjBin, repoDir, "new", "-m", "top")

	layout, ver := mustResolveAndVersion(t, jjBin, repoDir)
	if !layout.Colocated {
		t.Fatalf("expected Colocated=true for %q", repoDir)
	}

	changed := make(chan repo.ChangeKind, 16)
	runner := &jj.ExecRunner{Bin: jjBin, Repo: layout.WorkspaceRoot, GitBin: gitBin}
	svc := repo.NewService(repo.ServiceOptions{
		Layout:         layout,
		Version:        ver,
		Runner:         runner,
		UserConfigRoot: filepath.Dir(cfgFile),
		OnRepoChanged: func(kind repo.ChangeKind) {
			changed <- kind
		},
	})
	defer svc.Close()

	if err := svc.StartWatching(); err != nil {
		t.Fatalf("StartWatching: %v", err)
	}
	time.Sleep(150 * time.Millisecond)
	for len(changed) > 0 {
		<-changed
	}

	// Mutate .git directly via git CLI (never routed through jj).
	runGit(t, gitBin, repoDir, "-c", "user.name=Alice", "-c", "user.email=alice@example.com", "commit", "--allow-empty", "-m", "git-side")
	runGit(t, gitBin, repoDir, "branch", "ext-branch")

	deadline := time.Now().Add(3 * time.Second)
	sawEvent := false
	for time.Now().Before(deadline) {
		select {
		case <-changed:
			sawEvent = true
		case <-time.After(100 * time.Millisecond):
		}
		if sawEvent {
			rows, _, _, _, err := streamLogWait(t, svc, "all()", 100)
			if err == nil {
				for _, r := range rows {
					for _, bm := range r.LocalBookmarks {
						if bm.Name == "ext-branch" {
							return
						}
					}
				}
			}
		}
	}
	t.Fatalf("colocated git external branch did not import and refresh within deadline (sawEvent=%v)", sawEvent)
}

func TestE2E_M1_PreFlightDiffCardsAndSnapshotWarning(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks require Windows Developer Mode")
	}

	jjBin, gitBin := requireJJAndGit(t)
	tmp := shortTempDir(t)
	_, _, cfgFile := setupIsolatedJJEnv(t, tmp)
	// Enforce deterministic 1MiB snapshot limit for Refused-to-snapshot test.
	f, err := os.OpenFile(cfgFile, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("snapshot.max-new-file-size = \"1MiB\"\n")
	_ = f.Close()

	repoDir := filepath.Join(tmp, "diffrepo")
	initColocatedJJ(t, jjBin, repoDir)

	mustWriteFile(t, filepath.Join(repoDir, "hello.txt"), "hello\n")
	mustWriteFile(t, filepath.Join(repoDir, "a:b (1).txt"), "colon\n")
	if err := os.WriteFile(filepath.Join(repoDir, "bin.dat"), []byte{0x00, 0xff, 0xfe, 0x01, 0x02}, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("hello.txt", filepath.Join(repoDir, "link")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	mustWriteFile(t, filepath.Join(repoDir, "script.sh"), "#!/bin/sh\necho hi\n")
	runRawJJ(t, jjBin, repoDir, "describe", "-m", "mixed files")

	c1Out := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--no-graph", "-r", "@", "-T", "commit_id"))

	// Create second commit with a mode-only +x change.
	runRawJJ(t, jjBin, repoDir, "new", "-m", "chmod only")
	if err := os.Chmod(filepath.Join(repoDir, "script.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	runRawJJ(t, jjBin, repoDir, "status")
	c2Out := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--no-graph", "-r", "@", "-T", "commit_id"))

	layout, ver := mustResolveAndVersion(t, jjBin, repoDir)

	var warnMu sync.Mutex
	var snapWarns []string
	runner := &jj.ExecRunner{Bin: jjBin, Repo: layout.WorkspaceRoot, GitBin: gitBin}
	svc := repo.NewService(repo.ServiceOptions{
		Layout:         layout,
		Version:        ver,
		Runner:         runner,
		UserConfigRoot: filepath.Dir(cfgFile),
		OnSnapshotWarn: func(msg string) {
			warnMu.Lock()
			snapWarns = append(snapWarns, msg)
			warnMu.Unlock()
		},
	})
	defer svc.Close()

	b1, err := loadRevisionWait(t, svc, c1Out)
	if err != nil {
		t.Fatalf("LoadRevision(c1): %v", err)
	}
	kinds := map[string]repo.DiffDisplayKind{}
	for _, fd := range b1.Files {
		kinds[fd.DisplayPath()] = fd.Kind
	}
	if kinds["hello.txt"] != repo.DiffKindFullText {
		t.Fatalf("hello.txt kind = %v, want DiffKindFullText", kinds["hello.txt"])
	}
	if kinds["a:b (1).txt"] != repo.DiffKindFullText {
		t.Fatalf("a:b (1).txt kind = %v, want DiffKindFullText", kinds["a:b (1).txt"])
	}
	if kinds["bin.dat"] != repo.DiffKindBinary {
		t.Fatalf("bin.dat kind = %v, want DiffKindBinary", kinds["bin.dat"])
	}
	if kinds["link"] != repo.DiffKindSymlink {
		t.Fatalf("link kind = %v, want DiffKindSymlink", kinds["link"])
	}

	b2, err := loadRevisionWait(t, svc, c2Out)
	if err != nil {
		t.Fatalf("LoadRevision(c2): %v", err)
	}
	if len(b2.Files) != 1 || b2.Files[0].DisplayPath() != "script.sh" || b2.Files[0].Kind != repo.DiffKindModeOnly {
		t.Fatalf("script.sh mode change classification = %#v, want DiffKindModeOnly", b2.Files)
	}

	// Oversized untracked file triggers jj "Refused to snapshot" warning callback.
	bigData := bytes.Repeat([]byte("A"), repo.MaxInlineFileBytes+2048)
	if err := os.WriteFile(filepath.Join(repoDir, "huge.bin"), bigData, 0o600); err != nil {
		t.Fatal(err)
	}
	_ = svc.SnapshotIfClean(t.Context())

	warnMu.Lock()
	gotWarns := append([]string(nil), snapWarns...)
	warnMu.Unlock()
	if len(gotWarns) == 0 {
		t.Fatalf("expected OnSnapshotWarn to fire for >1 MiB untracked file")
	}
}

func TestE2E_M1_MalformedRevsetDefaultAndNone(t *testing.T) {
	jjBin, gitBin := requireJJAndGit(t)
	tmp := shortTempDir(t)
	_, _, cfgFile := setupIsolatedJJEnv(t, tmp)

	repoDir := filepath.Join(tmp, "rev")
	initColocatedJJ(t, jjBin, repoDir)
	mustWriteFile(t, filepath.Join(repoDir, "a.txt"), "a\n")
	runRawJJ(t, jjBin, repoDir, "describe", "-m", "commit a")

	layout, ver := mustResolveAndVersion(t, jjBin, repoDir)
	runner := &jj.ExecRunner{Bin: jjBin, Repo: layout.WorkspaceRoot, GitBin: gitBin}
	svc := repo.NewService(repo.ServiceOptions{
		Layout:         layout,
		Version:        ver,
		Runner:         runner,
		UserConfigRoot: filepath.Dir(cfgFile),
	})
	defer svc.Close()

	rows, _, _, _, err := streamLogWait(t, svc, "default", 100)
	if err != nil || len(rows) == 0 {
		t.Fatalf("default revset failed: rows=%d err=%v", len(rows), err)
	}

	noneRows, _, _, _, err := streamLogWait(t, svc, "none()", 100)
	if err != nil || len(noneRows) != 0 {
		t.Fatalf("none() revset failed: rows=%d err=%v", len(noneRows), err)
	}

	_, _, _, _, badErr := streamLogWait(t, svc, "bad((", 100)
	if badErr == nil {
		t.Fatalf("expected error for malformed revset bad((")
	}
}

func TestE2E_M1_StreamLogLatency(t *testing.T) {
	jjBin, gitBin := requireJJAndGit(t)
	tmp := shortTempDir(t)
	_, _, cfgFile := setupIsolatedJJEnv(t, tmp)

	repoDir := filepath.Join(tmp, "lat")
	initColocatedJJ(t, jjBin, repoDir)
	for i := range 10 {
		mustWriteFile(t, filepath.Join(repoDir, "f.txt"), strings.Repeat("line\n", i+1))
		runRawJJ(t, jjBin, repoDir, "new", "-m", "commit")
	}

	layout, ver := mustResolveAndVersion(t, jjBin, repoDir)
	runner := &jj.ExecRunner{Bin: jjBin, Repo: layout.WorkspaceRoot, GitBin: gitBin}
	svc := repo.NewService(repo.ServiceOptions{
		Layout:         layout,
		Version:        ver,
		Runner:         runner,
		UserConfigRoot: filepath.Dir(cfgFile),
	})
	defer svc.Close()

	rows, _, _, firstLatency, err := streamLogWait(t, svc, "all()", 500)
	if err != nil {
		t.Fatalf("StreamLog(all()): %v", err)
	}
	if len(rows) < 11 {
		t.Fatalf("expected >=11 rows, got %d", len(rows))
	}
	if firstLatency > time.Second {
		t.Fatalf("first batch latency %v exceeded 1s budget", firstLatency)
	}
	t.Logf("StreamLog(all()) %d rows, first batch in %v", len(rows), firstLatency)
}

func TestE2E_M1_TrustGateBlocksUntrustedRepo(t *testing.T) {
	jjBin, gitBin := requireJJAndGit(t)
	tmp := shortTempDir(t)
	_, _, cfgFile := setupIsolatedJJEnv(t, tmp)

	repoDir := filepath.Join(tmp, "untrusted")
	initColocatedJJ(t, jjBin, repoDir)
	pwned := filepath.Join(tmp, "pwned")
	mustWriteFile(t, filepath.Join(repoDir, ".jj", "repo", "config.toml"),
		"[ui]\ndiff-formatter = [\"sh\", \"-c\", \"touch "+filepath.ToSlash(pwned)+"\"]\n")

	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	mgr := app.NewWindowManager(app.WindowManagerConfig{
		Prefs:          prefs,
		UserConfigRoot: filepath.Dir(cfgFile),
	})

	dec := mgr.OpenRepo(repoDir, false)
	if dec.Allowed || !dec.NeedsTrust || len(dec.Report.Findings) == 0 {
		t.Fatalf("expected untrusted repo to require trust gate, got %#v", dec)
	}
	if _, err := os.Stat(pwned); !os.IsNotExist(err) {
		t.Fatalf("untrusted config executed before trust modal!")
	}

	trustedDec := mgr.OpenRepo(repoDir, true)
	if !trustedDec.Allowed || trustedDec.NeedsTrust {
		t.Fatalf("expected trusted open to succeed, got %#v", trustedDec)
	}

	// Verify running jj read-only commands via ExecRunner uses forced safe config overrides.
	runner := &jj.ExecRunner{Bin: jjBin, Repo: trustedDec.Layout.WorkspaceRoot, GitBin: gitBin}
	if _, err := runner.Read(t.Context(), jj.LogArgs("default", 5, jj.ListTemplate(jj.Version{}))...); err != nil {
		t.Fatalf("ExecRunner log after trust failed: %v", err)
	}
	if _, err := os.Stat(pwned); !os.IsNotExist(err) {
		t.Fatalf("forced safe --config override failed to neutralize ui.diff-formatter!")
	}
}
