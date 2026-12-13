package start_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/bridge"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/jjdl"
	"github.com/M1n-74316D65/jj-cliente/internal/views/askpass"
	"github.com/M1n-74316D65/jj-cliente/internal/views/start"
)

type fakeRunner struct {
	mu            sync.Mutex
	onWrite       func(ctx context.Context, args ...string) (jj.Result, error)
	onWriteStream func(ctx context.Context, onStderr jj.StreamFunc, extraEnv []string, args ...string) (jj.Result, error)
	calls         [][]string
}

func (f *fakeRunner) Read(_ context.Context, _ ...string) (jj.Result, error) {
	return jj.Result{}, nil
}

func (f *fakeRunner) Write(ctx context.Context, args ...string) (jj.Result, error) {
	f.mu.Lock()
	f.calls = append(f.calls, append([]string(nil), args...))
	fn := f.onWrite
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, args...)
	}
	return jj.Result{}, nil
}

func (f *fakeRunner) Stream(_ context.Context, _ jj.StreamFunc, _ ...string) (jj.Result, error) {
	return jj.Result{}, nil
}

func (f *fakeRunner) WriteStream(
	ctx context.Context,
	onStderr jj.StreamFunc,
	_ []byte,
	_ bool,
	extraEnv []string,
	args ...string,
) (jj.Result, error) {
	f.mu.Lock()
	f.calls = append(f.calls, append([]string(nil), args...))
	fn := f.onWriteStream
	f.mu.Unlock()
	if fn != nil {
		return fn(ctx, onStderr, extraEnv, args...)
	}
	return jj.Result{}, nil
}

func waitStartUI(t *testing.T, tt *ui.Tester, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; texts=%q", desc, tt.Texts())
}

func sendAskpassBridge(extraEnv []string, prompt string) (bridge.Response, error) {
	lookup := func(key string) string {
		for _, e := range extraEnv {
			if k, v, ok := strings.Cut(e, "="); ok && k == key {
				return v
			}
		}
		return ""
	}
	sock := lookup(bridge.EnvSock)
	token := lookup(bridge.EnvToken)
	reqID := lookup(bridge.EnvRequestID)

	network := "unix"
	addr := sock
	if trimmed, ok := strings.CutPrefix(sock, "tcp://"); ok {
		network = "tcp"
		addr = trimmed
	}
	conn, err := net.DialTimeout(network, addr, 3*time.Second)
	if err != nil {
		return bridge.Response{}, err
	}
	defer conn.Close()

	if err := json.NewEncoder(conn).Encode(bridge.Request{
		Token:     token,
		RequestID: reqID,
		Kind:      "askpass",
		Args:      []string{prompt},
	}); err != nil {
		return bridge.Response{}, err
	}
	var resp bridge.Response
	if err := json.NewDecoder(io.LimitReader(conn, 1<<16)).Decode(&resp); err != nil {
		return bridge.Response{}, err
	}
	return resp, nil
}

func TestStartScreen_CloneFlowWithAskpassCancelAndRedaction(t *testing.T) {
	destDir := filepath.Join(t.TempDir(), "cloned-dest")
	cloneURL := "https://git.example.com/org/repo.git"
	const secretTok = "supersecret-clone-tok"

	var askpassResp bridge.Response
	var askpassErr error

	m := start.NewModel("jj 0.48.0", true, nil, &app.FakeFolderPicker{Path: destDir})
	m.AskpassState.SetStore(askpass.NewFallbackStore(askpass.NewMemorySecretStore()))
	t.Cleanup(m.Close)

	var opened []string
	m.OnOpenPath = func(p string) { opened = append(opened, p) }

	runner := &fakeRunner{
		onWriteStream: func(ctx context.Context, onStderr jj.StreamFunc, extraEnv []string, args ...string) (jj.Result, error) {
			if onStderr != nil {
				_ = onStderr([]byte("Cloning into '" + destDir + "'..."))
			}
			askpassResp, askpassErr = sendAskpassBridge(extraEnv, "Password for 'https://alice@git.example.com':")
			if askpassErr != nil {
				return jj.Result{}, askpassErr
			}
			if !askpassResp.OK {
				return jj.Result{}, context.Canceled
			}
			if onStderr != nil {
				_ = onStderr([]byte("Counting objects: 50%"))
				_ = onStderr([]byte("Authenticated token=" + askpassResp.Value))
			}
			return jj.Result{}, nil
		},
	}
	m.Runner = runner

	tt := ui.NewTester(func() { start.View(m) }, 920, 680)
	t.Cleanup(tt.Close)

	// Open Clone dialog, enter URL, pick destination via FolderPicker, keep --colocate checked.
	if err := tt.Click("Clone Repository…"); err != nil {
		t.Fatalf("Click Clone Repository: %v", err)
	}
	if err := tt.Focus("Clone URL"); err != nil {
		t.Fatalf("Focus Clone URL: %v", err)
	}
	tt.Type(cloneURL)
	if err := tt.Click("Browse clone destination"); err != nil {
		t.Fatalf("Click Browse clone destination: %v", err)
	}
	if m.CloneDest.Peek() != destDir {
		t.Fatalf("CloneDest = %q, want %q", m.CloneDest.Peek(), destDir)
	}
	if err := tt.Click("Clone"); err != nil {
		t.Fatalf("Click Clone: %v", err)
	}

	// Askpass modal opens over Clone dialog.
	waitStartUI(t, tt, "Askpass modal visible during clone", func() bool {
		return m.AskpassState.Open.Peek() && tt.HasText("Authentication Required — Credential")
	})
	if err := tt.Focus("Askpass password input"); err != nil {
		t.Fatalf("Focus Askpass password input: %v", err)
	}
	tt.Type(secretTok)
	if err := tt.Click("Submit"); err != nil {
		t.Fatalf("Click Submit askpass: %v", err)
	}

	waitStartUI(t, tt, "Clone completes and calls OnOpenPath", func() bool {
		return !m.CloneRunning.Peek() && !m.CloneOpen.Peek() && len(opened) == 1
	})
	if askpassErr != nil || !askpassResp.OK || askpassResp.Value != secretTok {
		t.Fatalf("askpassResp = (%+v, %v), want OK with secret", askpassResp, askpassErr)
	}
	if opened[0] != destDir {
		t.Fatalf("opened = %v, want [%q]", opened, destDir)
	}
	wantArgs := jj.GitCloneArgs(cloneURL, destDir, true)
	if len(runner.calls) != 1 || !reflect.DeepEqual(runner.calls[0], wantArgs) {
		t.Fatalf("clone args = %#v, want %#v", runner.calls, wantArgs)
	}

	// Verify secret redaction in streamed CloneLines.
	joinedLines := strings.Join(m.CloneLines.Peek(), "\n")
	if strings.Contains(joinedLines, secretTok) {
		t.Fatalf("secret leaked in CloneLines: %q", joinedLines)
	}
	if !strings.Contains(joinedLines, "***") || !strings.Contains(joinedLines, "Counting objects: 50%") {
		t.Fatalf("expected redacted token and progress line in CloneLines, got: %q", joinedLines)
	}

	// Now verify PG / context cancellation via Cancel Clone button.
	blockedCancelled := make(chan struct{})
	runner.onWriteStream = func(ctx context.Context, _ jj.StreamFunc, _ []string, _ ...string) (jj.Result, error) {
		<-ctx.Done()
		close(blockedCancelled)
		return jj.Result{}, ctx.Err()
	}
	if err := tt.Click("Clone Repository…"); err != nil {
		t.Fatalf("reopen Clone Repository: %v", err)
	}
	if err := tt.Click("Clone"); err != nil {
		t.Fatalf("Click Clone 2nd time: %v", err)
	}
	waitStartUI(t, tt, "Cancel Clone button visible", func() bool {
		return m.CloneRunning.Peek() && tt.HasExactText("Cancel Clone")
	})
	if err := tt.Click("Cancel Clone"); err != nil {
		t.Fatalf("Click Cancel Clone: %v", err)
	}
	select {
	case <-blockedCancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Cancel Clone to cancel clone context")
	}
	waitStartUI(t, tt, "Clone stopped after cancel", func() bool {
		return !m.CloneRunning.Peek() && tt.HasText("Clone cancelled.")
	})
	if err := tt.Click("Close"); err != nil {
		t.Fatalf("Click Close after cancel: %v", err)
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked UI elements in clone test: %v", u)
	}
}

func TestStartScreen_InitFlowGitDetection(t *testing.T) {
	tmpRoot := t.TempDir()
	gitDir := filepath.Join(tmpRoot, "existing-git")
	plainDir := filepath.Join(tmpRoot, "plain-empty")
	if err := os.MkdirAll(filepath.Join(gitDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(plainDir, 0o755); err != nil {
		t.Fatal(err)
	}

	m := start.NewModel("jj 0.48.0", true, nil, &app.FakeFolderPicker{Path: gitDir})
	m.AskpassState.SetStore(askpass.NewFallbackStore(askpass.NewMemorySecretStore()))
	t.Cleanup(m.Close)

	runner := &fakeRunner{}
	m.Runner = runner

	var opened []string
	m.OnOpenPath = func(p string) { opened = append(opened, p) }

	tt := ui.NewTester(func() { start.View(m) }, 920, 680)
	t.Cleanup(tt.Close)

	// 1. Folder containing .git auto-enables --colocate.
	if err := tt.Click("Initialize Repository…"); err != nil {
		t.Fatalf("Click Initialize Repository: %v", err)
	}
	if err := tt.Click("Browse init folder"); err != nil {
		t.Fatalf("Click Browse init folder: %v", err)
	}
	waitStartUI(t, tt, "existing .git detected banner", func() bool {
		return m.InitHasGit.Peek() && m.InitColocate.Peek() && tt.HasText("Existing .git directory detected")
	})
	if err := tt.Click("Initialize"); err != nil {
		t.Fatalf("Click Initialize (.git): %v", err)
	}
	waitStartUI(t, tt, "Init completes for .git folder", func() bool {
		return !m.InitRunning.Peek() && !m.InitOpen.Peek() && len(opened) == 1
	})

	// 2. Folder without .git defaults --no-colocate.
	if err := tt.Click("Initialize Repository…"); err != nil {
		t.Fatalf("Click Initialize Repository 2nd: %v", err)
	}
	if err := tt.Focus("Init Folder"); err != nil {
		t.Fatalf("Focus Init Folder: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(plainDir)
	waitStartUI(t, tt, "plain dir disables default colocate", func() bool {
		return m.InitDest.Peek() == plainDir && !m.InitHasGit.Peek() && !m.InitColocate.Peek()
	})
	if err := tt.Click("Initialize"); err != nil {
		t.Fatalf("Click Initialize (plain): %v", err)
	}
	waitStartUI(t, tt, "Init completes for plain folder", func() bool {
		return !m.InitRunning.Peek() && !m.InitOpen.Peek() && len(opened) == 2
	})

	wantCalls := [][]string{
		jj.GitInitArgs(gitDir, true),
		jj.GitInitArgs(plainDir, false),
	}
	if !reflect.DeepEqual(runner.calls, wantCalls) {
		t.Fatalf("init calls = %#v, want %#v", runner.calls, wantCalls)
	}
	if !reflect.DeepEqual(opened, []string{gitDir, plainDir}) {
		t.Fatalf("opened = %#v, want [%q %q]", opened, gitDir, plainDir)
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked UI elements in init test: %v", u)
	}
}

func TestStartScreen_DownloadJJFlow(t *testing.T) {
	m := start.NewModel("jj not found", false, nil, &app.FakeFolderPicker{})
	m.AskpassState.SetStore(askpass.NewFallbackStore(askpass.NewMemorySecretStore()))
	t.Cleanup(m.Close)

	attempt := 0
	m.OnDownloadJJ = func(ctx context.Context, onDone func(jjBin, jjStatus string, jjOK bool, err error)) {
		attempt++
		cur := attempt
		go func() {
			if ctx == nil {
				onDone("", "", false, errors.New("nil context"))
				return
			}
			if cur == 1 {
				onDone("", "", false, jjdl.ErrChecksumMismatch)
				return
			}
			onDone("/tmp/downloaded/jj", "jj 0.48.0", true, nil)
		}()
	}

	tt := ui.NewTester(func() { start.View(m) }, 920, 680)
	t.Cleanup(tt.Close)

	if !tt.HasText("Download jj 0.48.0…") {
		t.Fatalf("expected Download jj 0.48.0 button when jj is missing; texts=%q", tt.Texts())
	}

	// First click simulates checksum failure: error banner appears, jj remains unavailable.
	if err := tt.Click("Download jj 0.48.0…"); err != nil {
		t.Fatalf("Click Download jj (attempt 1): %v", err)
	}
	waitStartUI(t, tt, "download failure banner shown", func() bool {
		return !m.DownloadingJJ.Peek() && strings.Contains(m.DownloadJJErr.Peek(), "checksum") && tt.HasText("checksum")
	})

	// Second click succeeds and reactively hides the missing banner & updates the status pill.
	if err := tt.Click("Download jj 0.48.0…"); err != nil {
		t.Fatalf("Click Download jj (attempt 2): %v", err)
	}
	waitStartUI(t, tt, "jj becomes available after verified download", func() bool {
		return m.JJOKSig.Peek() && m.JJBin == "/tmp/downloaded/jj" && tt.HasExactText("jj 0.48.0") && !tt.HasText("Download jj 0.48.0")
	})

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked UI elements in download jj test: %v", u)
	}
}

func TestDetectGitRepoRoot(t *testing.T) {
	tmpRoot := t.TempDir()
	gitRepo := filepath.Join(tmpRoot, "my-git-repo")
	gitNested := filepath.Join(gitRepo, "src", "pkg")
	if err := os.MkdirAll(filepath.Join(gitRepo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(gitNested, 0o755); err != nil {
		t.Fatal(err)
	}

	colocated := filepath.Join(tmpRoot, "already-jj")
	if err := os.MkdirAll(filepath.Join(colocated, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(colocated, ".jj"), 0o755); err != nil {
		t.Fatal(err)
	}

	plain := filepath.Join(tmpRoot, "plain-folder")
	if err := os.MkdirAll(plain, 0o755); err != nil {
		t.Fatal(err)
	}

	if g, j := start.DetectGitRepoRoot(gitNested); g != gitRepo || j != "" {
		t.Fatalf("DetectGitRepoRoot(nested) = (%q, %q), want (%q, \"\")", g, j, gitRepo)
	}
	if g, j := start.DetectGitRepoRoot(colocated); g != colocated || j != colocated {
		t.Fatalf("DetectGitRepoRoot(colocated) = (%q, %q), want (%q, %q)", g, j, colocated, colocated)
	}
	if g, j := start.DetectGitRepoRoot(plain); g != "" || j != "" {
		t.Fatalf("DetectGitRepoRoot(plain) = (%q, %q), want (\"\", \"\")", g, j)
	}
}

func TestStartScreen_ImportGitRepoFlow(t *testing.T) {
	tmpRoot := t.TempDir()
	gitRepo := filepath.Join(tmpRoot, "legacy-git-app")
	gitSubdir := filepath.Join(gitRepo, "cmd")
	if err := os.MkdirAll(filepath.Join(gitRepo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(gitSubdir, 0o755); err != nil {
		t.Fatal(err)
	}

	alreadyJJ := filepath.Join(tmpRoot, "colocated-app")
	if err := os.MkdirAll(filepath.Join(alreadyJJ, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(alreadyJJ, ".jj"), 0o755); err != nil {
		t.Fatal(err)
	}

	plainDir := filepath.Join(tmpRoot, "not-a-repo")
	if err := os.MkdirAll(plainDir, 0o755); err != nil {
		t.Fatal(err)
	}

	m := start.NewModel("jj 0.48.0", true, nil, &app.FakeFolderPicker{Path: gitSubdir})
	m.AskpassState.SetStore(askpass.NewFallbackStore(askpass.NewMemorySecretStore()))
	t.Cleanup(m.Close)

	runner := &fakeRunner{}
	m.Runner = runner

	var opened []string
	m.OnOpenPath = func(p string) { opened = append(opened, p) }

	tt := ui.NewTester(func() { start.View(m) }, 960, 680)
	t.Cleanup(tt.Close)

	// 1. Clicking Import Git Repo… opens the modal; picking a subdirectory of a Git repo resolves to the Git root.
	if err := tt.Click("Import Git Repo…"); err != nil {
		t.Fatalf("Click Import Git Repo…: %v", err)
	}
	if err := tt.Click("Browse Git repository"); err != nil {
		t.Fatalf("Click Browse Git repository: %v", err)
	}
	waitStartUI(t, tt, "Git repository detected banner visible", func() bool {
		return m.ImportGitRoot.Peek() == gitRepo && m.ImportJJRoot.Peek() == "" && tt.HasText("Git repository found at")
	})

	if err := tt.Click("Import & Open"); err != nil {
		t.Fatalf("Click Import & Open: %v", err)
	}
	waitStartUI(t, tt, "Import colocates and opens repo", func() bool {
		return !m.ImportRunning.Peek() && !m.ImportOpen.Peek() && len(opened) == 1
	})

	wantCalls := [][]string{jj.GitInitArgs(gitRepo, true)}
	if !reflect.DeepEqual(runner.calls, wantCalls) {
		t.Fatalf("import calls = %#v, want %#v", runner.calls, wantCalls)
	}
	if opened[0] != gitRepo {
		t.Fatalf("opened[0] = %q, want %q", opened[0], gitRepo)
	}

	// 2. Plain directory shows warning banner and does not invoke jj git init.
	m.OpenImportPrompt(plainDir)
	tt.Frame()
	if !tt.HasText("No .git repository found") {
		t.Fatalf("expected non-git warning banner; texts=%q", tt.Texts())
	}

	// 3. Already-jj workspace switches CTA to Open Workspace and opens directly without calling jj git init.
	m.OpenImportPrompt(alreadyJJ)
	tt.Frame()
	if !tt.HasText("already a Jujutsu workspace") {
		t.Fatalf("expected already-jj banner; texts=%q", tt.Texts())
	}
	if err := tt.Click("Open Workspace"); err != nil {
		t.Fatalf("Click Open Workspace: %v", err)
	}
	waitStartUI(t, tt, "Open Workspace opens directly", func() bool {
		return !m.ImportOpen.Peek() && len(opened) == 2
	})
	if opened[1] != alreadyJJ {
		t.Fatalf("opened[1] = %q, want %q", opened[1], alreadyJJ)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("expected no extra jj git init calls for already-jj repo, got %#v", runner.calls)
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked UI elements in import git test: %v", u)
	}
	if ow := tt.OwnedWrites(); len(ow) != 0 {
		t.Fatalf("owned writes in import git test: %v", ow)
	}
	if se := tt.StaticEffects(); len(se) != 0 {
		t.Fatalf("static effects in import git test: %v", se)
	}
}
