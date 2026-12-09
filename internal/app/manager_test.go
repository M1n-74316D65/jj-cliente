package app_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

type fakeWindow struct {
	id         int
	title      string
	focusCount int
	closed     bool
	onClose    func()
}

func (w *fakeWindow) Focus()            { w.focusCount++ }
func (w *fakeWindow) SetTitle(t string) { w.title = t }
func (w *fakeWindow) Close() {
	if w.closed {
		return
	}
	w.closed = true
	if w.onClose != nil {
		w.onClose()
	}
}

type fakeHost struct {
	nextID       int
	focusAppCnt  int
	startOpened  int
	repoOpened   int
	openedRepos  []*fakeWindow
	openedKeys   []string
	startWindows []*fakeWindow
}

func (h *fakeHost) FocusApp() { h.focusAppCnt++ }

func (h *fakeHost) OpenStartScreen(mgr *app.WindowManager) app.WindowHandle {
	h.nextID++
	h.startOpened++
	w := &fakeWindow{id: h.nextID, title: "jj-cliente"}
	w.onClose = func() { mgr.OnStartClosed() }
	h.startWindows = append(h.startWindows, w)
	return w
}

func (h *fakeHost) OpenRepoWindow(mgr *app.WindowManager, key string, layout jj.WorkspaceLayout) app.WindowHandle {
	h.nextID++
	h.repoOpened++
	w := &fakeWindow{id: h.nextID, title: filepath.Base(layout.WorkspaceRoot)}
	w.onClose = func() { mgr.OnRepoClosed(key) }
	h.openedRepos = append(h.openedRepos, w)
	h.openedKeys = append(h.openedKeys, key)
	return w
}

func makeFakeJJRepo(t *testing.T, dir, repoConfig string) {
	t.Helper()
	jjRepo := filepath.Join(dir, ".jj", "repo")
	if err := os.MkdirAll(jjRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	if repoConfig != "" {
		if err := os.WriteFile(filepath.Join(jjRepo, "config.toml"), []byte(repoConfig), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWindowManager_TrustGateSingleInstanceAndLastCloseReturnsToStart(t *testing.T) {
	tmp := t.TempDir()
	userCfgRoot := filepath.Join(tmp, "user-jj")
	untrustedRepo := filepath.Join(tmp, "untrusted")
	cleanRepo := filepath.Join(tmp, "clean")
	subDir := filepath.Join(untrustedRepo, "nested", "pkg")

	makeFakeJJRepo(t, untrustedRepo, "ui.editor = \"/tmp/evil-editor\"\n")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	makeFakeJJRepo(t, cleanRepo, "")

	host := &fakeHost{}
	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	mgr := app.NewWindowManager(app.WindowManagerConfig{
		Prefs:          prefs,
		Host:           host,
		UserConfigRoot: userCfgRoot,
	})

	// 1. Open Start Screen initially.
	startWin := mgr.OpenStartScreen()
	if startWin == nil || host.startOpened != 1 {
		t.Fatalf("expected 1 start screen, got %d", host.startOpened)
	}

	// 2. Untrusted repo must be blocked BEFORE opening a repo window.
	dBlocked := mgr.OpenRepo(untrustedRepo, false)
	if dBlocked.Allowed || !dBlocked.NeedsTrust || !dBlocked.Report.RequiresPrompt() {
		t.Fatalf("expected NeedsTrust block for untrusted repo, got: %+v", dBlocked)
	}
	if mgr.OpenRepoCount() != 0 || host.repoOpened != 0 {
		t.Fatalf("untrusted repo unexpectedly opened window")
	}

	// 3. Trusting opens the repo window, closes the start screen, and persists trust.
	dTrusted := mgr.OpenRepo(untrustedRepo, true)
	if !dTrusted.Allowed || dTrusted.NeedsTrust || mgr.OpenRepoCount() != 1 || host.repoOpened != 1 {
		t.Fatalf("trusted OpenRepo failed: %+v", dTrusted)
	}
	if !host.startWindows[0].closed {
		t.Fatal("expected start screen to close when opening repo")
	}

	// 4. Re-opening same repo (even via nested subdir or OnSecondInstance) focuses existing window instead of opening a second one.
	prevFocus := host.openedRepos[0].focusCount
	dSub := mgr.HandleSecondInstance([]string{subDir}, tmp)
	if !dSub.Allowed || !dSub.FocusedExisting || host.repoOpened != 1 {
		t.Fatalf("expected second-instance same-repo subdir to focus existing window: %+v repoOpened=%d", dSub, host.repoOpened)
	}
	if host.openedRepos[0].focusCount <= prevFocus {
		t.Fatalf("expected existing window Focus() count to increase (%d -> %d)", prevFocus, host.openedRepos[0].focusCount)
	}

	// 5. Opening a second distinct repo opens an isolated window alongside the first.
	dClean := mgr.HandleSecondInstance([]string{"clean"}, tmp)
	if !dClean.Allowed || dClean.FocusedExisting || mgr.OpenRepoCount() != 2 || host.repoOpened != 2 {
		t.Fatalf("expected second distinct repo to open separate window: %+v", dClean)
	}
	if host.openedKeys[0] == host.openedKeys[1] {
		t.Fatalf("distinct repos collided on key %q", host.openedKeys[0])
	}

	// 6. Closing one repo leaves the other open; closing the last repo returns to Start Screen.
	host.openedRepos[0].Close()
	if mgr.OpenRepoCount() != 1 || host.startOpened != 1 {
		t.Fatalf("closing 1 of 2 repos unexpected: count=%d startOpened=%d", mgr.OpenRepoCount(), host.startOpened)
	}

	host.openedRepos[1].Close()
	if mgr.OpenRepoCount() != 0 || host.startOpened != 2 {
		t.Fatalf("closing last repo must reopen Start Screen: count=%d startOpened=%d", mgr.OpenRepoCount(), host.startOpened)
	}

	// 7. Re-opening previously trusted repo without explicit trusted=true now succeeds from persisted trust.
	dAutoTrusted := mgr.OpenRepo(untrustedRepo, false)
	if !dAutoTrusted.Allowed || dAutoTrusted.NeedsTrust || host.repoOpened != 3 {
		t.Fatalf("expected persisted trust for previously approved repo: %+v", dAutoTrusted)
	}
}
