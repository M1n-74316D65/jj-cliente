package workspace_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/fakejj"
	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/keymap"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/updater"
	"github.com/M1n-74316D65/jj-cliente/internal/views/workspace"
)

func waitWS(t *testing.T, tt *ui.Tester, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		tt.Frame()
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s; texts=%v", desc, tt.Texts())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func assertWSZeroUntracked(t *testing.T, tt *ui.Tester) {
	t.Helper()
	tt.Frame()
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("unexpected untracked signal reads: %v", got)
	}
}

func encodeTestLogLine(prefix string, node jj.CommitNode) string {
	b, _ := json.Marshal(node)
	return prefix + "\x1f" + string(b)
}

func encodeTestDetailsLine(d jj.CommitDetails) string {
	b, _ := json.Marshal(d)
	return string(b)
}

func TestWorkspace_ReloadPreferencesKeymapRebindingAndSettingsPalette(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale(i18n.LangEnglish) })
	i18n.SetLocale(i18n.LangEnglish)

	nodeA := jj.CommitNode{
		CommitID:    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ChangeID:    "mmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmm",
		Subject:     "conflict commit A",
		Author:      jj.Signature{Name: "Ada", Email: "ada@example.com"},
		ChangeShort: jj.Shortest{Prefix: "mmmm", Rest: "mmmm"},
		CommitShort: jj.Shortest{Prefix: "aaaa", Rest: "aaaa"},
		WC:          true,
		Conflict:    true,
	}
	nodeB := jj.CommitNode{
		CommitID:    "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		ChangeID:    "nnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnnn",
		Subject:     "clean commit B",
		Author:      jj.Signature{Name: "Ada", Email: "ada@example.com"},
		ChangeShort: jj.Shortest{Prefix: "nnnn", Rest: "nnnn"},
		CommitShort: jj.Shortest{Prefix: "bbbb", Rest: "bbbb"},
	}
	nodeC := jj.CommitNode{
		CommitID:    "cccccccccccccccccccccccccccccccccccccccc",
		ChangeID:    "oooooooooooooooooooooooooooooooooooooooo",
		Subject:     "conflict commit C",
		Author:      jj.Signature{Name: "Ada", Email: "ada@example.com"},
		ChangeShort: jj.Shortest{Prefix: "oooo", Rest: "oooo"},
		CommitShort: jj.Shortest{Prefix: "cccc", Rest: "cccc"},
		Conflict:    true,
	}
	rootNode := jj.CommitNode{
		CommitID:  jj.RootCommitID,
		ChangeID:  jj.RootCommitID,
		Immutable: true,
		Root:      true,
	}

	r := &fakejj.Runner{
		OnStream: func(_ context.Context, fn jj.StreamFunc, _ ...string) (jj.Result, error) {
			_ = fn([]byte(encodeTestLogLine("@  ", nodeA)))
			_ = fn([]byte(encodeTestLogLine("○  ", nodeB)))
			_ = fn([]byte(encodeTestLogLine("×  ", nodeC)))
			_ = fn([]byte(encodeTestLogLine("◆  ", rootNode)))
			return jj.Result{}, nil
		},
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			if len(args) >= 2 && args[0] == "op" && args[1] == "log" {
				return jj.Result{Stdout: []byte("op1\n")}, nil
			}
			for _, a := range args {
				if strings.Contains(a, "diff.files()") {
					return jj.Result{}, nil
				}
			}
			if len(args) >= 2 && args[0] == "bookmark" {
				return jj.Result{}, nil
			}
			target := nodeA
			for i, a := range args {
				if a == "-r" && i+1 < len(args) {
					switch args[i+1] {
					case nodeB.CommitID:
						target = nodeB
					case nodeC.CommitID:
						target = nodeC
					}
				}
			}
			return jj.Result{Stdout: []byte(encodeTestDetailsLine(jj.CommitDetails{
				CommitID:    target.CommitID,
				ChangeID:    target.ChangeID,
				Subject:     target.Subject,
				Description: target.Subject,
				Author:      target.Author,
				Committer:   target.Author,
				ChangeShort: target.ChangeShort,
				CommitShort: target.CommitShort,
				WC:          target.WC,
				Conflict:    target.Conflict,
			}))}, nil
		},
	}

	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	svc := repo.NewService(repo.ServiceOptions{
		Layout: jj.WorkspaceLayout{
			WorkspaceRoot: "/tmp/ws-settings-repo",
			RepoDir:       "/tmp/ws-settings-repo/.jj/repo",
		},
		Version: jj.Version{Major: 0, Minor: 48, Patch: 0},
		Runner:  r,
	})
	t.Cleanup(svc.Close)

	m := workspace.NewModel(svc, prefs, nil)
	var settingsOpened atomic.Int32
	m.OnOpenSettings = func() {
		settingsOpened.Add(1)
	}

	tt := ui.NewTester(func() { m.View() }, 1280, 800)
	t.Cleanup(tt.Close)

	waitWS(t, tt, "initial workspace log populated", func() bool {
		return tt.HasText("conflict commit A") && tt.HasText("Settings")
	})
	assertWSZeroUntracked(t, tt)

	// 1. Update prefs & call ReloadPreferences -> verify DiffLayout, DiffContext,
	//    RevsetPresets, AutoSnapshot, Global keymap, and Single-key keymap apply live.
	_ = prefs.SetDiffLayout("split")
	_ = prefs.SetDiffContextLines(9)
	_ = prefs.SetAutoSnapshot(false)
	_ = prefs.SetRevsetPresets([]string{"default", "custom_preset()"})
	_ = prefs.SetKeymap(map[string]string{
		keymap.ActionGlobalCmdLog:    (ui.KeyShortcut{Mods: ui.Cmd | ui.Shift, Key: ui.KeyM}).Accelerator(),
		keymap.ActionLogNextConflict: (keymap.SingleKey{Key: ui.KeyPeriod}).Serialize(),
	})
	m.ReloadPreferences()

	waitWS(t, tt, "ReloadPreferences propagated to UI", func() bool {
		return m.DiffLayout.Peek() == editor.DiffSplit &&
			m.DiffContext.Peek() == 9 &&
			!svc.AutoSnapshot() &&
			tt.HasText("custom_preset()")
	})

	// 2. Old Cmd+L shortcut must no longer open Command Log; rebound Cmd+Shift+M must toggle it.
	tt.KeyPress(ui.Cmd, ui.KeyL)
	tt.Frame()
	if m.CmdLogOpen.Peek() {
		t.Fatalf("expected old shortcut Cmd+L not to open Command Log after rebind")
	}
	tt.KeyPress(ui.Cmd|ui.Shift, ui.KeyM)
	waitWS(t, tt, "new shortcut Cmd+Shift+M opens Command Log", func() bool {
		return m.CmdLogOpen.Peek()
	})
	// Close Command Log again with new shortcut.
	tt.KeyPress(ui.Cmd|ui.Shift, ui.KeyM)
	waitWS(t, tt, "new shortcut Cmd+Shift+M closes Command Log", func() bool {
		return !m.CmdLogOpen.Peek()
	})

	// 3. Rebound single-key ActionLogNextConflict ('.') cycles between nodeA and nodeC.
	if err := tt.Focus("Revisions"); err != nil {
		t.Fatalf("Focus Revisions: %v", err)
	}
	tt.KeyPress(0, ui.KeyPeriod)
	waitWS(t, tt, "period jumps to next conflicted commit C", func() bool {
		return m.SelectedCommitID.Peek() == nodeC.CommitID
	})
	// Default ActionLogPrevConflict ('[') jumps back to nodeA.
	tt.KeyPress(0, ui.KeyBracketLeft)
	waitWS(t, tt, "left bracket jumps back to conflicted commit A", func() bool {
		return m.SelectedCommitID.Peek() == nodeA.CommitID
	})

	// 4. Toolbar Settings button & Command Palette "settings" item invoke OnOpenSettings.
	if err := tt.Click("Settings"); err != nil {
		t.Fatalf("Click Settings toolbar button: %v", err)
	}
	if settingsOpened.Load() != 1 {
		t.Fatalf("expected OnOpenSettings once after toolbar click, got %d", settingsOpened.Load())
	}

	// Prove zero untracked reads across workspace/log/diff/keymap views before opening upstream command.Palette.
	assertWSZeroUntracked(t, tt)

	m.Palette.Open.Set(true)
	waitWS(t, tt, "command palette opened", func() bool {
		return tt.HasText("Command Palette")
	})
	tt.Type("Settings")
	waitWS(t, tt, "command palette filters Open Settings", func() bool {
		return tt.HasText("Open Settings…")
	})
	if err := tt.Click("Open Settings…"); err != nil {
		t.Fatalf("Click Open Settings in palette: %v", err)
	}
	waitWS(t, tt, "palette command triggered OnOpenSettings", func() bool {
		return settingsOpened.Load() == 2
	})
	tt.Frame()
	for _, u := range tt.Untracked() {
		if strings.Contains(u, "jj-cliente/") {
			t.Fatalf("unexpected untracked signal read in jj-cliente code: %s", u)
		}
	}
}

func TestWorkspace_UpdaterMenuGatingAndBanner(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale(i18n.LangEnglish) })
	i18n.SetLocale(i18n.LangEnglish)

	r := &fakejj.Runner{
		OnStream: func(_ context.Context, fn jj.StreamFunc, _ ...string) (jj.Result, error) {
			_ = fn([]byte(encodeTestLogLine("◆  ", jj.CommitNode{
				CommitID:  jj.RootCommitID,
				ChangeID:  jj.RootCommitID,
				Immutable: true,
				Root:      true,
			})))
			return jj.Result{}, nil
		},
		OnRead: func(_ context.Context, _ ...string) (jj.Result, error) {
			return jj.Result{Stdout: []byte("op1\n")}, nil
		},
	}

	// 1. Disabled MyGoBackend hides "Check for Updates…" from palette.
	svc1 := repo.NewService(repo.ServiceOptions{
		Layout:  jj.WorkspaceLayout{WorkspaceRoot: "/tmp/ws-upd-disabled", RepoDir: "/tmp/ws-upd-disabled/.jj/repo"},
		Version: jj.Version{Major: 0, Minor: 48, Patch: 0},
		Runner:  r,
	})
	t.Cleanup(svc1.Close)
	prefs1 := app.NewAppPrefs(app.NewMemoryPrefsStore())
	mDisabled := workspace.NewModel(svc1, prefs1, nil)
	mDisabled.Updater = updater.NewManager(prefs1, updater.NewMyGoBackend(nil))

	tt1 := ui.NewTester(func() { mDisabled.View() }, 1200, 760)
	t.Cleanup(tt1.Close)
	waitWS(t, tt1, "workspace ready (updater disabled)", func() bool { return tt1.HasText("Refresh") })
	mDisabled.Palette.Open.Set(true)
	waitWS(t, tt1, "palette open", func() bool { return tt1.HasText("Command Palette") })
	tt1.Type("Check for Updates")
	tt1.Frame()
	if tt1.HasText("Check for Updates…") {
		t.Fatalf("expected Check for Updates hidden when Updater.Enabled() == false")
	}

	// 2. Enabled LocalVerifierBackend exposes palette action and renders banner on check.
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	payload := []byte("new-jj-cliente")
	_ = tw.WriteHeader(&tar.Header{Name: "jj-cliente", Mode: 0o755, Size: int64(len(payload))})
	_, _ = tw.Write(payload)
	_ = tw.Close()
	_ = gw.Close()
	sum := sha256.Sum256(buf.Bytes())
	sig := updater.SignDigest(priv, sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/v2.tar.gz" {
			_, _ = w.Write(buf.Bytes())
			return
		}
		_ = json.NewEncoder(w).Encode(updater.Manifest{
			Version:   "0.2.0",
			URL:       srv.URL + "/v2.tar.gz",
			Size:      int64(buf.Len()),
			Signature: sig,
		})
	}))
	t.Cleanup(srv.Close)

	svc2 := repo.NewService(repo.ServiceOptions{
		Layout:  jj.WorkspaceLayout{WorkspaceRoot: "/tmp/ws-upd-enabled", RepoDir: "/tmp/ws-upd-enabled/.jj/repo"},
		Version: jj.Version{Major: 0, Minor: 48, Patch: 0},
		Runner:  r,
	})
	t.Cleanup(svc2.Close)
	prefs2 := app.NewAppPrefs(app.NewMemoryPrefsStore())
	mEnabled := workspace.NewModel(svc2, prefs2, nil)
	mEnabled.Updater = updater.NewManager(prefs2, &updater.LocalVerifierBackend{
		IsEnabled:      true,
		CurrentVersion: "0.1.0",
		PublicKey:      pub,
		Source:         &updater.GitHubReleaseSource{BaseURL: srv.URL, AllowLoopbackHTTP: true},
		InstallDir:     t.TempDir(),
	})

	tt2 := ui.NewTester(func() { mEnabled.View() }, 1200, 760)
	t.Cleanup(tt2.Close)
	waitWS(t, tt2, "workspace ready (updater enabled)", func() bool { return tt2.HasText("Refresh") })
	mEnabled.Palette.Open.Set(true)
	waitWS(t, tt2, "palette open", func() bool { return tt2.HasText("Command Palette") })
	tt2.Type("Check for Updates")
	waitWS(t, tt2, "palette lists Check for Updates", func() bool {
		return tt2.HasText("Check for Updates…")
	})
	if err := tt2.Click("Check for Updates…"); err != nil {
		t.Fatalf("Click Check for Updates…: %v", err)
	}
	waitWS(t, tt2, "update available banner displayed", func() bool {
		return tt2.HasText("Update 0.2.0 is available.") && tt2.HasText("Install Update")
	})
}
