package e2e_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/bridge"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/views/askpass"
	"github.com/M1n-74316D65/jj-cliente/internal/views/oplog"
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

func buildAskpassBin(t *testing.T, outDir string) string {
	t.Helper()
	exeExt := ""
	if runtime.GOOS == "windows" {
		exeExt = ".exe"
	}
	return buildModuleBinary(t, "github.com/M1n-74316D65/jj-cliente/cmd/jj-cliente-askpass", filepath.Join(outDir, "jj-cliente-askpass"+exeExt))
}

func findGitHTTPBackend(t *testing.T, gitBin string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), gitBin, "--exec-path").Output()
	if err != nil {
		t.Fatalf("git --exec-path: %v", err)
	}
	execDir := strings.TrimSpace(string(out))
	name := "git-http-backend"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	backend := filepath.Join(execDir, name)
	if _, err := os.Stat(backend); err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("git-http-backend not found at %q: %v", backend, err)
		}
		t.Skipf("git-http-backend unavailable at %q: %v", backend, err)
	}
	return backend
}

func isPIDAliveE2E(pid int) bool {
	if pid <= 0 {
		return false
	}
	if runtime.GOOS == "windows" {
		out, err := exec.Command("tasklist", "/NH", "/FO", "CSV", "/FI", "PID eq "+strconv.Itoa(pid)).Output()
		if err != nil {
			return false
		}
		return strings.Contains(string(out), `"`+strconv.Itoa(pid)+`"`)
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	if err := proc.Signal(syscall.Signal(0)); err != nil {
		return false
	}
	if runtime.GOOS == "linux" {
		if data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat"); err == nil {
			s := string(data)
			if rparen := strings.LastIndexByte(s, ')'); rparen >= 0 && rparen+2 < len(s) && s[rparen+2] == 'Z' {
				return false
			}
		}
	}
	return true
}

func TestE2E_M4_AskpassAuthCancelAndRedaction(t *testing.T) {
	jjBin, gitBin := requireJJAndGit(t)
	httpBackend := findGitHTTPBackend(t, gitBin)
	clienteBin := buildClienteBin(t)
	askpassBin := buildAskpassBin(t, filepath.Dir(clienteBin))

	tmpRoot := shortTempDir(t)
	_, _, _ = setupIsolatedJJEnv(t, tmpRoot)

	// Isolate away any system/global OS credential helpers (macOS osxkeychain, Windows manager).
	emptyGitCfg := filepath.Join(tmpRoot, "empty-gitconfig")
	mustWriteFile(t, emptyGitCfg, "[credential]\n\thelper =\n")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", emptyGitCfg)

	remoteParent := filepath.Join(tmpRoot, "http-remotes")
	remoteDir := filepath.Join(remoteParent, "remote.git")
	mustMkdirAll(t, remoteParent)
	runGit(t, gitBin, remoteParent, "init", "--bare", remoteDir)
	runGit(t, gitBin, remoteDir, "config", "http.receivepack", "true")

	const (
		wantUser = "alice"
		wantPass = "s3cr3t-pass-42"
	)
	expectedAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte(wantUser+":"+wantPass))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != expectedAuth {
			w.Header().Set("WWW-Authenticate", `Basic realm="jj-test"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		(&cgi.Handler{
			Path:       httpBackend,
			Dir:        remoteParent,
			InheritEnv: []string{"PATH", "SYSTEMROOT", "COMSPEC", "TMP", "TEMP", "HOME"},
			Env: []string{
				"GIT_PROJECT_ROOT=" + remoteParent,
				"GIT_HTTP_EXPORT_ALL=1",
				"REMOTE_USER=" + wantUser,
			},
		}).ServeHTTP(w, r)
	}))
	defer srv.Close()

	repoDir := filepath.Join(tmpRoot, "repo")
	initColocatedJJ(t, jjBin, repoDir)
	runGit(t, gitBin, repoDir, "config", "credential.helper", "")
	runRawJJ(t, jjBin, repoDir, "git", "remote", "add", "origin", srv.URL+"/remote.git")
	mustWriteFile(t, filepath.Join(repoDir, "auth.txt"), "v1 auth\n")
	runRawJJ(t, jjBin, repoDir, "describe", "-m", "initial authed commit")
	runRawJJ(t, jjBin, repoDir, "bookmark", "create", "main", "-r", "@")

	layout, err := jj.ResolveWorkspace(repoDir)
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
		Layout:        layout,
		Version:       ver,
		Runner:        runner,
		ToolBinary:    clienteBin,
		AskpassBinary: askpassBin,
	})
	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	m := workspace.NewModel(svc, prefs, nil)
	m.AskpassState.SetStore(askpass.NewFallbackStore(askpass.NewMemorySecretStore()))
	t.Cleanup(func() {
		m.Close()
		svc.Close()
	})

	var (
		promptCount atomic.Int32
		mu          sync.Mutex
		lastReq     bridge.Request
	)
	m.AskpassState.OnPromptOpened = func(req bridge.Request) {
		promptCount.Add(1)
		mu.Lock()
		lastReq = req
		mu.Unlock()
	}

	tt := ui.NewTester(m.View, 1280, 900)
	t.Cleanup(tt.Close)
	waitLogReady(t, tt, m)

	// 1. HTTP Basic Auth push -> Username prompt -> Password prompt -> push succeeds & secret redacted -> 2nd push hits cache.
	if err := tt.Click("Push"); err != nil {
		t.Fatalf("Click Push: %v", err)
	}
	waitUIE2E(t, tt, "Remotes dialog ready for HTTP push", func() bool {
		return m.RemotesState.Open.Peek() && m.RemotesState.SelectedBookmark.Peek() == "main"
	})
	if err := tt.Click("Confirm Push"); err != nil {
		t.Fatalf("Click Confirm Push: %v", err)
	}

	waitUIE2E(t, tt, "Askpass Username modal opens", func() bool {
		return m.AskpassState.Open.Peek() && m.AskpassState.Kind.Peek() == askpass.PromptUsername
	})
	if err := tt.Focus("Askpass text input"); err != nil {
		t.Fatalf("Focus Askpass username input: %v", err)
	}
	tt.Type(wantUser)
	if err := tt.Click("Submit"); err != nil {
		t.Fatalf("Click Submit username: %v", err)
	}

	waitUIE2E(t, tt, "Askpass Password modal opens", func() bool {
		return m.AskpassState.Open.Peek() && m.AskpassState.Kind.Peek() == askpass.PromptPassword
	})
	if err := tt.Focus("Askpass password input"); err != nil {
		t.Fatalf("Focus Askpass password input: %v", err)
	}
	tt.Type(wantPass)
	if err := tt.Click("Submit"); err != nil {
		t.Fatalf("Click Submit password: %v", err)
	}

	waitUIE2E(t, tt, "HTTP authed push completes", func() bool {
		return !m.RemotesState.Running.Peek() &&
			m.RemotesState.Phase.Peek() == remotes.PhaseDone &&
			m.RemotesState.ErrMsg.Peek() == ""
	})
	pushedSHA1 := strings.TrimSpace(runGit(t, gitBin, remoteDir, "rev-parse", "refs/heads/main"))
	if pushedSHA1 == "" {
		t.Fatal("expected refs/heads/main pushed over HTTP Basic Auth")
	}

	// Verify secret redaction in Command Log and Remotes log panel.
	for _, e := range svc.CommandLog().Entries() {
		if strings.Contains(e.Command, wantPass) || strings.Contains(e.Stderr, wantPass) {
			t.Fatalf("CommandLog leaked secret in entry: %+v", e)
		}
		for _, a := range e.Args {
			if strings.Contains(a, wantPass) {
				t.Fatalf("CommandLog leaked secret in Args: %v", e.Args)
			}
		}
	}
	for _, ln := range m.RemotesState.LogLines.Peek() {
		if strings.Contains(ln, wantPass) {
			t.Fatalf("Remotes log panel leaked secret: %q", ln)
		}
	}

	if err := tt.Click("Done"); err != nil {
		t.Fatalf("Click Done: %v", err)
	}
	waitUIE2E(t, tt, "Remotes dialog closed after first HTTP push", func() bool {
		return !m.RemotesState.Open.Peek()
	})

	// Second push on same host must reuse cached username+password with zero prompts.
	runRawJJ(t, jjBin, repoDir, "new", "main", "-m", "cached authed commit")
	mustWriteFile(t, filepath.Join(repoDir, "auth.txt"), "v2 cached\n")
	runRawJJ(t, jjBin, repoDir, "bookmark", "set", "main", "-r", "@")
	m.Refresh()
	waitLogReady(t, tt, m)

	beforeCachedPrompts := promptCount.Load()
	if err := tt.Click("Push"); err != nil {
		t.Fatalf("Click Push (2): %v", err)
	}
	waitUIE2E(t, tt, "Remotes dialog ready for cached push", func() bool {
		return m.RemotesState.Open.Peek() && m.RemotesState.SelectedBookmark.Peek() == "main"
	})
	if err := tt.Click("Confirm Push"); err != nil {
		t.Fatalf("Click Confirm Push (2): %v", err)
	}
	waitUIE2E(t, tt, "second cached push completes without prompts", func() bool {
		return !m.RemotesState.Running.Peek() &&
			m.RemotesState.Phase.Peek() == remotes.PhaseDone &&
			m.RemotesState.ErrMsg.Peek() == ""
	})
	if promptCount.Load() != beforeCachedPrompts {
		t.Fatalf("expected cached credentials to avoid prompting, prompts increased %d -> %d", beforeCachedPrompts, promptCount.Load())
	}
	pushedSHA2 := strings.TrimSpace(runGit(t, gitBin, remoteDir, "rev-parse", "refs/heads/main"))
	if pushedSHA2 == "" || pushedSHA2 == pushedSHA1 {
		t.Fatalf("expected remote main to advance beyond %s, got %s", pushedSHA1, pushedSHA2)
	}
	if err := tt.Click("Done"); err != nil {
		t.Fatalf("Click Done 2: %v", err)
	}
	waitUIE2E(t, tt, "Remotes dialog closed 2", func() bool {
		return !m.RemotesState.Open.Peek()
	})

	// 2. RF #8: Cancel during live askpass prompt -> PG killed < 2s, zero orphan PIDs, queue unblocked.
	m.AskpassState.SetStore(askpass.NewFallbackStore(askpass.NewMemorySecretStore()))
	runRawJJ(t, jjBin, repoDir, "new", "main", "-m", "cancel askpass commit")
	mustWriteFile(t, filepath.Join(repoDir, "auth.txt"), "v3 cancel\n")
	runRawJJ(t, jjBin, repoDir, "bookmark", "set", "main", "-r", "@")
	m.Refresh()
	waitLogReady(t, tt, m)

	if err := tt.Click("Push"); err != nil {
		t.Fatalf("Click Push (cancel flow): %v", err)
	}
	waitUIE2E(t, tt, "Remotes dialog ready for cancel flow", func() bool {
		return m.RemotesState.Open.Peek() && m.RemotesState.SelectedBookmark.Peek() == "main"
	})
	if err := tt.Click("Confirm Push"); err != nil {
		t.Fatalf("Click Confirm Push (cancel flow): %v", err)
	}
	waitUIE2E(t, tt, "Askpass prompt opens for live git/jj process group", func() bool {
		return m.AskpassState.Open.Peek()
	})

	mu.Lock()
	askpassPID := lastReq.PID
	mu.Unlock()
	if askpassPID <= 0 {
		t.Fatalf("expected live askpass child PID > 0, got %+v", lastReq)
	}

	cancelStart := time.Now()
	if err := tt.Click("Cancel Auth"); err != nil {
		t.Fatalf("Click Cancel Auth: %v", err)
	}
	waitUIE2E(t, tt, "Push stops promptly after Cancel Auth", func() bool {
		return !m.RemotesState.Running.Peek() && !m.AskpassState.Open.Peek()
	})
	if elapsed := time.Since(cancelStart); elapsed >= 2*time.Second {
		t.Fatalf("process-group cancel took %v (want < 2s)", elapsed)
	}
	if m.RemotesState.ErrMsg.Peek() == "" {
		t.Fatal("expected error message in Remotes dialog after Cancel Auth")
	}

	pidDeadDeadline := time.Now().Add(2 * time.Second)
	for isPIDAliveE2E(askpassPID) && time.Now().Before(pidDeadDeadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if isPIDAliveE2E(askpassPID) {
		t.Fatalf("orphan askpass child PID %d still alive >2s after cancel", askpassPID)
	}

	// Write queue must be completely unblocked right after cancel.
	postCh := svc.Submit(t.Context(), repo.WriteOp{
		Label:    "Describe after cancel",
		Args:     jj.DescribeStdinArgs("@"),
		Stdin:    []byte("queue unblocked after cancel"),
		HasStdin: true,
		Undoable: true,
	})
	select {
	case res := <-postCh:
		if res.Err != nil {
			t.Fatalf("follow-up queued write failed after askpass cancel: %v", res.Err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("write queue remained blocked after askpass cancel")
	}

	if err := tt.Click("Done"); err != nil {
		t.Fatalf("Click Done after cancel: %v", err)
	}
	waitUIE2E(t, tt, "Remotes dialog closed 3", func() bool {
		return !m.RemotesState.Open.Peek()
	})

	// 3. SSH host-key verification yes/no prompt via jj-cliente-askpass subprocess.
	srvBridge := svc.BridgeServer()
	if srvBridge == nil {
		t.Fatal("expected initialized per-Service bridge server")
	}
	sshSess := askpass.NewSession(m.AskpassState, func() {})
	dispatch := func(fn func()) {
		if p := m.GetPost(); p != nil {
			p(fn)
			return
		}
		fn()
	}
	runSSHSub := func(reqID, button string) {
		unreg := srvBridge.Register(reqID, func(hctx context.Context, req bridge.Request) bridge.Response {
			return sshSess.Handle(hctx, req, dispatch)
		})
		defer unreg()

		type out struct {
			code int
			out  string
			err  string
		}
		doneCh := make(chan out, 1)
		go func() {
			cmd := exec.Command(askpassBin, "The authenticity of host 'example.com' can't be established.\nED25519 key fingerprint is SHA256:abc123xyz.\nAre you sure you want to continue connecting (yes/no/[fingerprint])?")
			cmd.Env = append(bridge.StripEnv(os.Environ()),
				bridge.EnvSock+"="+srvBridge.Path,
				bridge.EnvToken+"="+srvBridge.Token,
				bridge.EnvRequestID+"="+reqID,
			)
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			err := cmd.Run()
			code := 0
			if err != nil {
				if ee, ok := err.(*exec.ExitError); ok {
					code = ee.ExitCode()
				} else {
					code = -1
				}
			}
			doneCh <- out{code: code, out: stdout.String(), err: stderr.String()}
		}()

		waitUIE2E(t, tt, "SSH host-key prompt opens for "+button, func() bool {
			return m.AskpassState.Open.Peek() &&
				m.AskpassState.Kind.Peek() == askpass.PromptHostKeyYesNo &&
				tt.HasText("SHA256:abc123xyz")
		})
		if err := tt.Click(button); err != nil {
			t.Fatalf("Click %q: %v", button, err)
		}
		res := <-doneCh
		if res.code != 0 {
			t.Fatalf("askpass SSH host-key failed: code=%d stderr=%q", res.code, res.err)
		}
		wantVal := "yes\n"
		if strings.Contains(button, "no") {
			wantVal = "no\n"
		}
		if res.out != wantVal {
			t.Fatalf("askpass stdout = %q, want %q", res.out, wantVal)
		}
	}
	runSSHSub("ssh-hk-yes", "Trust & Continue (yes)")
	runSSHSub("ssh-hk-no", "Reject (no)")

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked elements in E2E askpass flow: %v", u)
	}
}

func TestE2E_M4_OpLogAtOpRestoreRevertAndUndo(t *testing.T) {
	jjBin, gitBin := requireJJAndGit(t)
	tmpRoot := shortTempDir(t)
	_, _, _ = setupIsolatedJJEnv(t, tmpRoot)

	repoDir := filepath.Join(tmpRoot, "repo")
	initColocatedJJ(t, jjBin, repoDir)

	mustWriteFile(t, filepath.Join(repoDir, "a.txt"), "step one\n")
	runRawJJ(t, jjBin, repoDir, "describe", "-m", "step one")
	opStep1 := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "op", "log", "--no-graph", "-n", "1", "-T", "id"))

	runRawJJ(t, jjBin, repoDir, "new", "-m", "step two")
	mustWriteFile(t, filepath.Join(repoDir, "b.txt"), "step two\n")
	runRawJJ(t, jjBin, repoDir, "status")
	opStep2 := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "op", "log", "--no-graph", "-n", "1", "-T", "id"))

	runRawJJ(t, jjBin, repoDir, "new", "-m", "temp three")
	mustWriteFile(t, filepath.Join(repoDir, "c.txt"), "step three\n")
	runRawJJ(t, jjBin, repoDir, "describe", "-m", "step three")
	opStep3 := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "op", "log", "--no-graph", "-n", "1", "-T", "id"))

	hasSubject := func(rows []jj.LogRow, subj string) bool {
		for _, r := range rows {
			if r.Subject == subj {
				return true
			}
		}
		return false
	}

	layout, err := jj.ResolveWorkspace(repoDir)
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
	waitUIE2E(t, tt, "initial log shows all 3 steps", func() bool {
		rows := m.RawRows.Peek()
		return hasSubject(rows, "step one") && hasSubject(rows, "step two") && hasSubject(rows, "step three")
	})

	// Open Op Log drawer.
	if err := tt.Click("Op Log"); err != nil {
		t.Fatalf("Click Op Log: %v", err)
	}
	waitUIE2E(t, tt, "Op Log lists at least 3 operations", func() bool {
		return m.OpLogOpen.Peek() &&
			!m.OpLogState.Loading.Peek() &&
			len(m.OpLogState.Ops.Peek()) >= 3 &&
			tt.HasText(oplog.ShortOpID(opStep1)) &&
			tt.HasText(oplog.ShortOpID(opStep3))
	})

	// Helper to scroll within the left Op Log list so any target row is in viewport before clicking.
	scrollAndClickOp := func(label string) {
		t.Helper()
		if err := tt.Click(label); err == nil {
			return
		}
		// Locate a point inside the left op list column below the header.
		listPt := ui.Point{X: 160, Y: 740}
		if r, ok := tt.Find("Close Op Log"); ok {
			listPt = ui.Point{X: 160, Y: r.Y + r.H + 60}
		}
		// Reset scroll to the top, then step gradually down so rows are never overshot.
		tt.Scroll(listPt, 0, -2000)
		if err := tt.Click(label); err == nil {
			return
		}
		for range 30 {
			tt.Scroll(listPt, 0, 40)
			if err := tt.Click(label); err == nil {
				return
			}
		}
		if err := tt.Click(label); err != nil {
			t.Fatalf("Click %q after scrolling Op Log: %v", label, err)
		}
	}

	// Inspect opStep1 -> enters --at-op read-only preview and renders log matching opStep1.
	short1 := oplog.ShortOpID(opStep1)
	scrollAndClickOp("Inspect op " + short1)
	waitUIE2E(t, tt, "--at-op preview shows opStep1 log state", func() bool {
		rows := m.RawRows.Peek()
		return m.AtOpID.Peek() == opStep1 &&
			svc.ReadOnlyAtOp() &&
			!m.LoadingLog.Peek() &&
			hasSubject(rows, "step one") &&
			!hasSubject(rows, "step two") &&
			!hasSubject(rows, "step three") &&
			tt.HasText("Viewing repo at operation "+short1+" — read-only") &&
			tt.HasText("Return to present") &&
			!m.OpLogState.DetailLoading.Peek() &&
			m.OpLogState.DetailText.Peek() != ""
	})
	if detail := m.OpLogState.DetailText.Peek(); !strings.Contains(detail, "step one") {
		t.Fatalf("expected op show output for opStep1 to mention 'step one', got:\n%s", detail)
	}

	// Programmatic write while --at-op must fail with ErrReadOnlyAtOp and leave head untouched.
	blockedRes := <-svc.Submit(t.Context(), repo.WriteOp{
		Label:    "Blocked while --at-op",
		Args:     jj.CommitArgs("should fail"),
		Undoable: true,
	})
	var cliErr *jj.CLIError
	if !errors.As(blockedRes.Err, &cliErr) || cliErr.Kind != jj.ErrReadOnlyAtOp {
		t.Fatalf("expected ErrReadOnlyAtOp from svc.Submit, got %v", blockedRes.Err)
	}
	if gotHead := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "op", "log", "--no-graph", "-n", "1", "-T", "id")); gotHead != opStep3 {
		t.Fatalf("head op changed during --at-op write attempt: got %q want %q", gotHead, opStep3)
	}

	// Compare opStep2 vs currently selected opStep1 via `op diff`.
	short2 := oplog.ShortOpID(opStep2)
	scrollAndClickOp("Compare op " + short2)
	waitUIE2E(t, tt, "Op Diff output loaded", func() bool {
		return m.OpLogState.DetailMode.Peek() == oplog.DetailModeDiff &&
			!m.OpLogState.DetailLoading.Peek() &&
			strings.Contains(m.OpLogState.DetailText.Peek(), "From operation:")
	})

	// Restore to opStep1 via UI confirmation AlertDialog -> log matches opStep1 in present.
	if err := tt.Click("Restore to this op…"); err != nil {
		t.Fatalf("Click Restore to this op: %v", err)
	}
	waitUIE2E(t, tt, "Confirm Restore dialog opens", func() bool {
		return tt.HasExactText("Confirm Restore")
	})
	if err := tt.Click("Confirm Restore"); err != nil {
		t.Fatalf("Click Confirm Restore: %v", err)
	}
	waitUIE2E(t, tt, "Restore exits --at-op and matches opStep1 state", func() bool {
		rows := m.RawRows.Peek()
		return m.AtOpID.Peek() == "" &&
			!svc.ReadOnlyAtOp() &&
			!m.LoadingLog.Peek() &&
			hasSubject(rows, "step one") &&
			!hasSubject(rows, "step two") &&
			!hasSubject(rows, "step three") &&
			!tt.HasText("Return to present")
	})

	// Click Undo -> restores full 3-step history.
	if err := tt.Click("Undo"); err != nil {
		t.Fatalf("Click Undo after op restore: %v", err)
	}
	waitUIE2E(t, tt, "Undo brings back step two and step three", func() bool {
		rows := m.RawRows.Peek()
		return !m.LoadingLog.Peek() &&
			hasSubject(rows, "step one") &&
			hasSubject(rows, "step two") &&
			hasSubject(rows, "step three")
	})

	// Select opStep3 (`describe -m "step three"`) and revert it via `op revert` confirmation.
	short3 := oplog.ShortOpID(opStep3)
	waitUIE2E(t, tt, "Op Log shows opStep3 after restore+undo", func() bool {
		return !m.OpLogState.Loading.Peek() && tt.HasText(short3)
	})
	scrollAndClickOp("Inspect op " + short3)
	waitUIE2E(t, tt, "opStep3 selected", func() bool {
		return m.OpLogState.SelectedOpID.Peek() == opStep3 && !m.OpLogState.DetailLoading.Peek()
	})
	if err := tt.Click("Revert this op…"); err != nil {
		t.Fatalf("Click Revert this op: %v", err)
	}
	waitUIE2E(t, tt, "Confirm Revert dialog opens", func() bool {
		return tt.HasExactText("Confirm Revert")
	})
	if err := tt.Click("Confirm Revert"); err != nil {
		t.Fatalf("Click Confirm Revert: %v", err)
	}
	waitUIE2E(t, tt, "Revert rolls back opStep3 description to temp three", func() bool {
		rows := m.RawRows.Peek()
		return m.AtOpID.Peek() == "" &&
			!m.LoadingLog.Peek() &&
			hasSubject(rows, "temp three") &&
			!hasSubject(rows, "step three")
	})

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked elements in E2E OpLog flow: %v", u)
	}
}

func TestE2E_M4_EvologTabInterDiffs(t *testing.T) {
	jjBin, gitBin := requireJJAndGit(t)
	tmpRoot := shortTempDir(t)
	_, _, _ = setupIsolatedJJEnv(t, tmpRoot)

	repoDir := filepath.Join(tmpRoot, "repo")
	initColocatedJJ(t, jjBin, repoDir)

	mustWriteFile(t, filepath.Join(repoDir, "evo.txt"), "evo-v1\n")
	runRawJJ(t, jjBin, repoDir, "describe", "-m", "evo v1")
	mustWriteFile(t, filepath.Join(repoDir, "evo.txt"), "evo-v2-marker\n")
	runRawJJ(t, jjBin, repoDir, "describe", "-m", "evo v2")

	layout, err := jj.ResolveWorkspace(repoDir)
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

	if err := tt.Click("Evolog"); err != nil {
		t.Fatalf("Click Evolog tab: %v", err)
	}
	waitUIE2E(t, tt, "Evolog entries loaded with inter-diff", func() bool {
		return m.RightTab.Peek() == 1 &&
			!m.EvologState.Loading.Peek() &&
			len(m.EvologState.Entries.Peek()) >= 2 &&
			tt.HasText("inter-diff")
	})

	// Pick the evolution entry that carries the evo-v2-marker inter-diff.
	var diffCommit string
	for _, e := range m.EvologState.Entries.Peek() {
		if strings.Contains(e.InterDiff, "evo-v2-marker") {
			diffCommit = e.Commit.CommitID
			break
		}
	}
	if diffCommit == "" {
		t.Fatalf("expected an evolog entry with evo-v2-marker in InterDiff, entries=%+v", m.EvologState.Entries.Peek())
	}
	shortC := diffCommit
	if len(shortC) > 8 {
		shortC = shortC[:8]
	}
	if err := tt.Click("Evolog version " + shortC); err != nil {
		t.Fatalf("Click Evolog version %s: %v", shortC, err)
	}
	waitUIE2E(t, tt, "Evolog inter-diff editor renders hunk", func() bool {
		info, ok := tt.AccessNamed("New text")
		return tt.HasText("Version "+shortC) && ok && strings.Contains(info.Value, "evo-v2-marker")
	})

	// Switch back to Changes tab cleanly.
	if err := tt.Click("Changes"); err != nil {
		t.Fatalf("Click Changes tab: %v", err)
	}
	waitUIE2E(t, tt, "Changes tab active again", func() bool {
		return m.RightTab.Peek() == 0 && tt.HasText("evo.txt")
	})

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked elements in E2E Evolog flow: %v", u)
	}
}
