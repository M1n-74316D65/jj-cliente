package e2e_test

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/views/askpass"
	"github.com/M1n-74316D65/jj-cliente/internal/views/workspace"
)

func TestE2E_M4_DualRepoRemoteIsolation(t *testing.T) {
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

	remoteParent := filepath.Join(tmpRoot, "remotes")
	remoteA := filepath.Join(remoteParent, "remote-a.git")
	remoteB := filepath.Join(remoteParent, "remote-b.git")
	mustMkdirAll(t, remoteParent)
	runGit(t, gitBin, remoteParent, "init", "--bare", remoteA)
	runGit(t, gitBin, remoteA, "config", "http.receivepack", "true")
	runGit(t, gitBin, remoteParent, "init", "--bare", remoteB)
	runGit(t, gitBin, remoteB, "config", "http.receivepack", "true")

	const (
		userA = "aliceA"
		passA = "secretA-999"
		userB = "bobB"
		passB = "secretB-777"
	)

	makeAuthServer := func(wantUser, wantPass string) *httptest.Server {
		expectedAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte(wantUser+":"+wantPass))
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != expectedAuth {
				w.Header().Set("WWW-Authenticate", `Basic realm="jj-iso-test"`)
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
	}

	srvA := makeAuthServer(userA, passA)
	defer srvA.Close()
	srvB := makeAuthServer(userB, passB)
	defer srvB.Close()

	uA, err := url.Parse(srvA.URL)
	if err != nil {
		t.Fatalf("parse srvA URL: %v", err)
	}
	uB, err := url.Parse(srvB.URL)
	if err != nil {
		t.Fatalf("parse srvB URL: %v", err)
	}
	hostA := uA.Host
	hostB := uB.Host
	if hostA == hostB {
		t.Fatalf("expected distinct loopback hosts/ports, got %q == %q", hostA, hostB)
	}

	sharedStore := askpass.NewFallbackStore(askpass.NewMemorySecretStore())

	setupWorkspace := func(name, remoteURL, fileName, commitMsg string) (*repo.Service, *workspace.Model, *ui.Tester, string) {
		t.Helper()
		dir := filepath.Join(tmpRoot, name)
		initColocatedJJ(t, jjBin, dir)
		runGit(t, gitBin, dir, "config", "credential.helper", "")
		runRawJJ(t, jjBin, dir, "git", "remote", "add", "origin", remoteURL)
		mustWriteFile(t, filepath.Join(dir, fileName), commitMsg+"\n")
		runRawJJ(t, jjBin, dir, "describe", "-m", commitMsg)
		runRawJJ(t, jjBin, dir, "bookmark", "create", "main", "-r", "@")

		layout, err := jj.ResolveWorkspace(dir)
		if err != nil {
			t.Fatalf("ResolveWorkspace(%s): %v", dir, err)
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
		m.AskpassState.SetStore(sharedStore)
		t.Cleanup(func() {
			m.Close()
			svc.Close()
		})
		tt := ui.NewTester(m.View, 1280, 860)
		t.Cleanup(tt.Close)
		waitLogReady(t, tt, m)
		return svc, m, tt, dir
	}

	svcA, mA, ttA, _ := setupWorkspace("repo-a", srvA.URL+"/remote-a.git", "a.txt", "repoA initial")
	svcB, mB, ttB, dirB := setupWorkspace("repo-b", srvB.URL+"/remote-b.git", "b.txt", "repoB initial")

	completeAskpassPush := func(name string, tt *ui.Tester, m *workspace.Model, user, pass string, verifyWhile func()) {
		t.Helper()
		if err := tt.Click("Push"); err != nil {
			t.Fatalf("%s Click Push: %v", name, err)
		}
		waitUIE2E(t, tt, name+" Remotes Push modal opens", func() bool {
			return m.RemotesState.Open.Peek() &&
				!m.RemotesState.LoadingRemotes.Peek() &&
				m.RemotesState.SelectedRemote.Peek() == "origin" &&
				tt.HasExactText("Confirm Push")
		})
		if err := tt.Click("Confirm Push"); err != nil {
			t.Fatalf("%s Click Confirm Push: %v", name, err)
		}

		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			tt.Frame()
			if verifyWhile != nil {
				verifyWhile()
			}
			if !m.RemotesState.Running.Peek() && !m.AskpassState.Open.Peek() {
				if m.RemotesState.ErrMsg.Peek() != "" {
					t.Fatalf("%s Push failed: %s", name, m.RemotesState.ErrMsg.Peek())
				}
				return
			}
			if m.AskpassState.Open.Peek() {
				switch m.AskpassState.Kind.Peek() {
				case askpass.PromptUsername:
					if err := tt.Focus("Askpass text input"); err != nil {
						t.Fatalf("%s Focus username input: %v", name, err)
					}
					tt.Key(ui.Cmd, ui.KeyA)
					tt.Type(user)
					if err := tt.Click("Submit"); err != nil {
						t.Fatalf("%s Click Submit username: %v", name, err)
					}
				case askpass.PromptPassword, askpass.PromptGeneric:
					if err := tt.Focus("Askpass password input"); err != nil {
						t.Fatalf("%s Focus password input: %v", name, err)
					}
					tt.Key(ui.Cmd, ui.KeyA)
					tt.Type(pass)
					if err := tt.Click("Submit"); err != nil {
						t.Fatalf("%s Click Submit password: %v", name, err)
					}
				case askpass.PromptHostKeyYesNo:
					if err := tt.Click("Trust & Continue (yes)"); err != nil {
						t.Fatalf("%s Click Trust host key: %v", name, err)
					}
				}
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("%s timed out waiting for push completion (running=%v askpassOpen=%v err=%q)",
			name, m.RemotesState.Running.Peek(), m.AskpassState.Open.Peek(), m.RemotesState.ErrMsg.Peek())
	}

	// 1. Trigger Push on Repo A and pause right when Repo A blocks on Askpass.
	if err := ttA.Click("Push"); err != nil {
		t.Fatalf("Repo A Click Push: %v", err)
	}
	waitUIE2E(t, ttA, "Repo A Push modal ready", func() bool {
		return mA.RemotesState.Open.Peek() &&
			!mA.RemotesState.LoadingRemotes.Peek() &&
			mA.RemotesState.SelectedRemote.Peek() == "origin" &&
			ttA.HasExactText("Confirm Push")
	})
	if err := ttA.Click("Confirm Push"); err != nil {
		t.Fatalf("Repo A Click Confirm Push: %v", err)
	}
	waitUIE2E(t, ttA, "Repo A paused waiting on Askpass prompt", func() bool {
		return mA.RemotesState.Running.Peek() && mA.AskpassState.Open.Peek()
	})

	// Helper asserting Repo A is still genuinely blocked waiting on Askpass.
	assertRepoAStillBlocked := func() {
		ttA.Frame()
		if !mA.RemotesState.Running.Peek() || !mA.AskpassState.Open.Peek() {
			t.Fatalf("expected Repo A still blocked on askpass; running=%v askpassOpen=%v err=%q",
				mA.RemotesState.Running.Peek(), mA.AskpassState.Open.Peek(), mA.RemotesState.ErrMsg.Peek())
		}
	}

	// 2. While Repo A is blocked, execute a write operation (Describe) on Repo B -> completes cleanly.
	describeCount := func(s *repo.Service) int {
		n := 0
		for _, e := range s.CommandLog().Entries() {
			args := stripJJGlobalFlags(e.Args)
			if e.IsWrite && len(args) > 0 && args[0] == "describe" {
				n++
			}
		}
		return n
	}
	beforeDescB := describeCount(svcB)
	mB.DescribeState.DraftText.Set("repoB updated while A blocked")
	ttB.Frame()
	if err := ttB.Click("Describe (⌘S)"); err != nil {
		t.Fatalf("Repo B Click Describe: %v", err)
	}
	waitUIE2E(t, ttB, "Repo B Describe finishes while Repo A is blocked", func() bool {
		assertRepoAStillBlocked()
		return describeCount(svcB) > beforeDescB && !mB.LoadingLog.Peek() && !mB.LoadingRev.Peek()
	})
	if descOut := runRawJJ(t, jjBin, dirB, "log", "--no-graph", "-r", "main", "-T", "description"); !strings.Contains(descOut, "repoB updated while A blocked") {
		t.Fatalf("expected Repo B describe persisted immediately while Repo A blocked, got %q", descOut)
	}

	// 3. While Repo A is STILL blocked on Askpass, complete a full authed Push on Repo B.
	completeAskpassPush("RepoB", ttB, mB, userB, passB, assertRepoAStillBlocked)
	assertRepoAStillBlocked()

	if pushedB := strings.TrimSpace(runGit(t, gitBin, remoteB, "rev-parse", "--verify", "refs/heads/main")); pushedB == "" {
		t.Fatal("expected remoteB.git refs/heads/main after Repo B push")
	}

	// 4. Verify per-host secret scoping: host B cached bobB/secretB-777, host A has nothing yet.
	if gotB, err := sharedStore.Get(askpass.SecretKey(hostB, userB)); err != nil || string(gotB) != passB {
		t.Fatalf("sharedStore[%s/%s] = (%q, %v), want %q", hostB, userB, gotB, err, passB)
	}
	if gotCross, err := sharedStore.Get(askpass.SecretKey(hostA, userB)); !errors.Is(err, askpass.ErrSecretNotFound) {
		t.Fatalf("expected ErrSecretNotFound for cross-host lookup %s/%s, got (%q, %v)", hostA, userB, gotCross, err)
	}
	if gotAInit, err := sharedStore.Get(askpass.SecretKey(hostA, userA)); !errors.Is(err, askpass.ErrSecretNotFound) {
		t.Fatalf("expected ErrSecretNotFound before Repo A submits secret, got (%q, %v)", gotAInit, err)
	}

	// 5. Unblock Repo A by finishing its Askpass prompts and verify its push & isolated secret.
	deadlineA := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadlineA) {
		ttA.Frame()
		if !mA.RemotesState.Running.Peek() && !mA.AskpassState.Open.Peek() {
			if mA.RemotesState.ErrMsg.Peek() != "" {
				t.Fatalf("Repo A Push failed: %s", mA.RemotesState.ErrMsg.Peek())
			}
			break
		}
		if mA.AskpassState.Open.Peek() {
			switch mA.AskpassState.Kind.Peek() {
			case askpass.PromptUsername:
				if err := ttA.Focus("Askpass text input"); err != nil {
					t.Fatalf("Repo A Focus username input: %v", err)
				}
				ttA.Key(ui.Cmd, ui.KeyA)
				ttA.Type(userA)
				if err := ttA.Click("Submit"); err != nil {
					t.Fatalf("Repo A Click Submit username: %v", err)
				}
			case askpass.PromptPassword, askpass.PromptGeneric:
				if err := ttA.Focus("Askpass password input"); err != nil {
					t.Fatalf("Repo A Focus password input: %v", err)
				}
				ttA.Key(ui.Cmd, ui.KeyA)
				ttA.Type(passA)
				if err := ttA.Click("Submit"); err != nil {
					t.Fatalf("Repo A Click Submit password: %v", err)
				}
			case askpass.PromptHostKeyYesNo:
				if err := ttA.Click("Trust & Continue (yes)"); err != nil {
					t.Fatalf("Repo A Click Trust host key: %v", err)
				}
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if mA.RemotesState.Running.Peek() || mA.AskpassState.Open.Peek() {
		t.Fatalf("Repo A push did not finish after askpass completion; running=%v askpass=%v err=%q",
			mA.RemotesState.Running.Peek(), mA.AskpassState.Open.Peek(), mA.RemotesState.ErrMsg.Peek())
	}
	if pushedA := strings.TrimSpace(runGit(t, gitBin, remoteA, "rev-parse", "--verify", "refs/heads/main")); pushedA == "" {
		t.Fatal("expected remoteA.git refs/heads/main after Repo A push")
	}

	// Confirm both hosts retain independent secrets cleanly.
	if gotA, err := sharedStore.Get(askpass.SecretKey(hostA, userA)); err != nil || string(gotA) != passA {
		t.Fatalf("sharedStore[%s/%s] = (%q, %v), want %q", hostA, userA, gotA, err, passA)
	}
	if gotB, err := sharedStore.Get(askpass.SecretKey(hostB, userB)); err != nil || string(gotB) != passB {
		t.Fatalf("sharedStore[%s/%s] after Repo A = (%q, %v), want %q", hostB, userB, gotB, err, passB)
	}

	// Verify neither repo's CommandLog leaked either secret.
	for _, svc := range []*repo.Service{svcA, svcB} {
		for _, entry := range svc.CommandLog().Entries() {
			for _, secret := range []string{passA, passB} {
				if strings.Contains(entry.Command, secret) || strings.Contains(entry.Stderr, secret) {
					t.Fatalf("secret leaked in CommandLog: cmd=%q stderr=%q", entry.Command, entry.Stderr)
				}
				if slices.ContainsFunc(entry.Args, func(a string) bool { return strings.Contains(a, secret) }) {
					t.Fatalf("secret leaked in CommandLog args: %v", entry.Args)
				}
			}
		}
	}

	if u := ttA.Untracked(); len(u) != 0 {
		t.Fatalf("untracked UI elements in Repo A: %v", u)
	}
	if u := ttB.Untracked(); len(u) != 0 {
		t.Fatalf("untracked UI elements in Repo B: %v", u)
	}
}
