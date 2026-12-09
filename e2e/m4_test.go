package e2e_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/views/remotes"
	"github.com/M1n-74316D65/jj-cliente/internal/views/workspace"
)

func TestE2E_M4_FetchPushDryRunAndEmptyDesc(t *testing.T) {
	jjBin, gitBin := requireJJAndGit(t)
	tmpRoot := shortTempDir(t)
	_, _, _ = setupIsolatedJJEnv(t, tmpRoot)

	remoteDir := filepath.Join(tmpRoot, "remote.git")
	repoADir := filepath.Join(tmpRoot, "repo-a")
	repoBDir := filepath.Join(tmpRoot, "repo-b")

	runGit(t, gitBin, tmpRoot, "init", "--bare", remoteDir)
	initColocatedJJ(t, jjBin, repoADir)
	runRawJJ(t, jjBin, repoADir, "git", "remote", "add", "origin", remoteDir)
	mustWriteFile(t, filepath.Join(repoADir, "f.txt"), "v1 empty desc\n")
	runRawJJ(t, jjBin, repoADir, "status")
	runRawJJ(t, jjBin, repoADir, "bookmark", "create", "main", "-r", "@")

	layout, err := jj.ResolveWorkspace(repoADir)
	if err != nil {
		t.Fatalf("ResolveWorkspace: %v", err)
	}
	ver, err := jj.CheckBinaryVersion(t.Context(), jjBin)
	if err != nil {
		t.Fatalf("CheckBinaryVersion: %v", err)
	}
	runner := &jj.ExecRunner{
		Bin:    jjBin,
		Repo:   layout.WorkspaceRoot,
		GitBin: gitBin,
	}
	svc := repo.NewService(repo.ServiceOptions{
		Layout:  layout,
		Version: ver,
		Runner:  runner,
	})
	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	m := workspace.NewModel(svc, prefs, nil)
	t.Cleanup(func() {
		m.Close()
		svc.Close()
	})
	tt := ui.NewTester(m.View, 1280, 900)
	t.Cleanup(tt.Close)

	waitLogReady(t, tt, m)

	// 1. Push commit with empty description -> smart refusal -> Push with --allow-empty-description.
	if err := tt.Click("Push"); err != nil {
		t.Fatalf("Click Push toolbar button: %v", err)
	}
	waitUIE2E(t, tt, "Remotes dialog opens in Push mode with origin+main", func() bool {
		return m.RemotesState.Open.Peek() &&
			m.RemotesState.SelectedRemote.Peek() == "origin" &&
			m.RemotesState.SelectedBookmark.Peek() == "main"
	})

	if err := tt.Click("Preview Push (--dry-run)"); err != nil {
		t.Fatalf("Click Preview Push: %v", err)
	}
	waitUIE2E(t, tt, "empty description refusal action shown", func() bool {
		return tt.HasText("Push with --allow-empty-description") && tt.HasText("Describe first")
	})

	// Bare remote must still have zero refs before overriding refusal.
	if out := strings.TrimSpace(runGit(t, gitBin, remoteDir, "for-each-ref")); out != "" {
		t.Fatalf("expected empty bare remote after rejected dry-run, got refs:\n%s", out)
	}

	if err := tt.Click("Push with --allow-empty-description"); err != nil {
		t.Fatalf("Click Push with --allow-empty-description: %v", err)
	}
	waitUIE2E(t, tt, "push with --allow-empty-description succeeds", func() bool {
		return !m.RemotesState.Running.Peek() &&
			m.RemotesState.Phase.Peek() == remotes.PhaseDone &&
			m.RemotesState.ErrMsg.Peek() == ""
	})
	firstRemoteSHA := strings.TrimSpace(runGit(t, gitBin, remoteDir, "rev-parse", "refs/heads/main"))
	if firstRemoteSHA == "" {
		t.Fatal("expected refs/heads/main on bare remote after push")
	}

	if err := tt.Click("Done"); err != nil {
		t.Fatalf("Click Done after first push: %v", err)
	}
	waitUIE2E(t, tt, "Remotes dialog closed", func() bool {
		return !m.RemotesState.Open.Peek()
	})

	// 2. Describe a new child commit -> --dry-run preview must NOT push -> Confirm Push pushes.
	runRawJJ(t, jjBin, repoADir, "new", "main", "-m", "second release")
	mustWriteFile(t, filepath.Join(repoADir, "f.txt"), "v2 release\n")
	runRawJJ(t, jjBin, repoADir, "bookmark", "set", "main", "-r", "@")
	m.Refresh()
	waitLogReady(t, tt, m)

	if err := tt.Click("Push"); err != nil {
		t.Fatalf("Click Push toolbar button (2): %v", err)
	}
	waitUIE2E(t, tt, "Push modal ready for second release", func() bool {
		return m.RemotesState.Open.Peek() && m.RemotesState.SelectedRemote.Peek() == "origin"
	})

	if err := tt.Click("Preview Push (--dry-run)"); err != nil {
		t.Fatalf("Click Preview Push (2): %v", err)
	}
	waitUIE2E(t, tt, "dry-run preview text rendered", func() bool {
		txt := m.RemotesState.PreviewText.Peek()
		return !m.RemotesState.PreviewLoading.Peek() &&
			strings.Contains(txt, "Changes to push to origin:") &&
			strings.Contains(txt, "Dry-run requested, not pushing.")
	})
	if curRemoteSHA := strings.TrimSpace(runGit(t, gitBin, remoteDir, "rev-parse", "refs/heads/main")); curRemoteSHA != firstRemoteSHA {
		t.Fatalf("--dry-run mutated bare remote! got %s, want %s", curRemoteSHA, firstRemoteSHA)
	}

	if err := tt.Click("Confirm Push"); err != nil {
		t.Fatalf("Click Confirm Push: %v", err)
	}
	waitUIE2E(t, tt, "second push completed", func() bool {
		return !m.RemotesState.Running.Peek() &&
			m.RemotesState.Phase.Peek() == remotes.PhaseDone &&
			m.RemotesState.ErrMsg.Peek() == ""
	})
	secondRemoteSHA := strings.TrimSpace(runGit(t, gitBin, remoteDir, "rev-parse", "refs/heads/main"))
	if secondRemoteSHA == "" || secondRemoteSHA == firstRemoteSHA {
		t.Fatalf("expected bare remote main to advance from %s, got %s", firstRemoteSHA, secondRemoteSHA)
	}

	if err := tt.Click("Done"); err != nil {
		t.Fatalf("Click Done after second push: %v", err)
	}
	waitUIE2E(t, tt, "Remotes dialog closed 2", func() bool {
		return !m.RemotesState.Open.Peek()
	})

	// 3. Peer clones bare remote, commits & pushes -> repo A fetches via UI Fetch dialog.
	cloneCmd := exec.CommandContext(t.Context(), jjBin, "git", "clone", remoteDir, repoBDir)
	if out, err := cloneCmd.CombinedOutput(); err != nil {
		t.Fatalf("jj git clone failed: %v\n%s", err, out)
	}
	runRawJJ(t, jjBin, repoBDir, "bookmark", "track", "main@origin")
	runRawJJ(t, jjBin, repoBDir, "new", "main@origin", "-m", "peer change")
	mustWriteFile(t, filepath.Join(repoBDir, "peer.txt"), "from peer\n")
	runRawJJ(t, jjBin, repoBDir, "bookmark", "set", "main", "-r", "@")
	runRawJJ(t, jjBin, repoBDir, "git", "push", "--bookmark", "main")
	peerRemoteSHA := strings.TrimSpace(runGit(t, gitBin, remoteDir, "rev-parse", "refs/heads/main"))
	if peerRemoteSHA == "" || peerRemoteSHA == secondRemoteSHA {
		t.Fatalf("expected peer push to advance remote main beyond %s, got %s", secondRemoteSHA, peerRemoteSHA)
	}

	if err := tt.Click("Fetch"); err != nil {
		t.Fatalf("Click Fetch toolbar button: %v", err)
	}
	waitUIE2E(t, tt, "Fetch dialog opened", func() bool {
		return m.RemotesState.Open.Peek() && m.RemotesState.Mode.Peek() == remotes.ModeFetch
	})
	if err := tt.Click("Start Fetch"); err != nil {
		t.Fatalf("Click Start Fetch: %v", err)
	}
	waitUIE2E(t, tt, "Fetch completed cleanly", func() bool {
		return !m.RemotesState.Running.Peek() &&
			m.RemotesState.Phase.Peek() == remotes.PhaseDone &&
			m.RemotesState.ErrMsg.Peek() == "" &&
			!m.LoadingLog.Peek()
	})

	bmList := runRawJJ(t, jjBin, repoADir, "bookmark", "list", "--all-remotes", "-T", jj.BookmarkTemplate(ver))
	bms, err := jj.ParseBookmarks([]byte(bmList))
	if err != nil {
		t.Fatalf("ParseBookmarks after fetch: %v", err)
	}
	foundPeerCommit := false
	for _, b := range bms {
		if b.Name == "main" && b.Remote == "origin" && len(b.Target) > 0 && b.Target[0] != nil {
			if strings.Contains(bmList, peerRemoteSHA[:12]) || *b.Target[0] != "" {
				// Confirm peer commit is now visible in repo A log as main@origin.
				target := *b.Target[0]
				subj := strings.TrimSpace(runRawJJ(t, jjBin, repoADir, "log", "--ignore-working-copy", "--no-graph", "-r", target, "-T", "description.first_line()"))
				if subj == "peer change" {
					foundPeerCommit = true
				}
			}
		}
	}
	if !foundPeerCommit {
		t.Fatalf("expected main@origin in repo A to resolve to 'peer change', got:\n%s", bmList)
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked elements in E2E remotes flow: %v", u)
	}
}
