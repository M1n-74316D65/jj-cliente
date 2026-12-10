package crashreport_test

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/views/crashreport"
)

func TestCrashReportDialog_OptInViewOpenIssueAndDismiss(t *testing.T) {
	app.RegisterCrashSecret("ui-crash-secret-42")
	logPath := filepath.Join(t.TempDir(), "crash.log")
	raw := "panic: https://user:pw@example.com/repo.git secret=ui-crash-secret-42\n" +
		strings.Repeat("trace line\n", 500)
	if err := app.WriteCrashLog(logPath, raw); err != nil {
		t.Fatal(err)
	}
	pending, err := app.ReadPendingCrashLog(logPath)
	if err != nil {
		t.Fatal(err)
	}

	st := crashreport.NewState(logPath, pending, "v0.1.0")
	tt := ui.NewTester(func() { crashreport.View(st) }, 800, 600)
	t.Cleanup(tt.Close)

	if !st.Open.Peek() {
		t.Fatal("expected crash report dialog to open automatically for pending crash.log")
	}
	if !tt.HasText("jj-cliente closed unexpectedly") {
		t.Fatalf("missing crash dialog title in %q", tt.Texts())
	}
	if len(tt.OpenedURLs()) != 0 {
		t.Fatalf("expected zero URLs opened automatically before click, got %v", tt.OpenedURLs())
	}

	// Click View to inspect redacted crash output.
	if err := tt.Click("View"); err != nil {
		t.Fatalf("Click View: %v", err)
	}
	tt.Frame()
	if !st.ShowDetails.Peek() || !tt.HasText("trace line") || !tt.HasText("Hide") {
		t.Fatalf("expected crash details visible after View click; texts=%q", tt.Texts())
	}
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "ui-crash-secret-42") || strings.Contains(txt, "user:pw") {
			t.Fatalf("crash details leaked secret/creds: %q", txt)
		}
	}

	// Click Open GitHub Issue -> uses default ui.Current().OpenURL path cleanly.
	if err := tt.Click("Open GitHub Issue"); err != nil {
		t.Fatalf("Click Open GitHub Issue: %v", err)
	}
	tt.Frame()
	urls := tt.OpenedURLs()
	if len(urls) != 1 {
		t.Fatalf("OpenedURLs count = %d, want 1 (%v)", len(urls), urls)
	}
	parsed, err := url.Parse(urls[0])
	if err != nil {
		t.Fatalf("invalid opened issue URL %q: %v", urls[0], err)
	}
	if parsed.Host != "github.com" || parsed.Path != "/M1n-74316D65/jj-cliente/issues/new" {
		t.Fatalf("unexpected GitHub issue URL: %q", urls[0])
	}
	body := parsed.Query().Get("body")
	if strings.Contains(body, "ui-crash-secret-42") || strings.Contains(body, "user:pw") {
		t.Fatalf("opened issue URL leaked secret/creds: %q", body)
	}
	if !strings.Contains(body, "... [truncated]") {
		t.Fatalf("expected truncated crash log in issue body, len=%d", len(body))
	}

	// Click Dismiss -> removes crash.log and closes dialog.
	if err := tt.Click("Dismiss"); err != nil {
		t.Fatalf("Click Dismiss: %v", err)
	}
	tt.Frame()
	if st.Open.Peek() {
		t.Fatal("expected crash report dialog closed after Dismiss")
	}
	if _, statErr := os.Stat(logPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected %s deleted on Dismiss, got err=%v", logPath, statErr)
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked reads in crashreport dialog: %v", u)
	}
}
