package app_test

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
)

func TestWriteCrashLog_RedactsSecretsAndURLCreds(t *testing.T) {
	app.RegisterCrashSecret("crash-secret-token-99")
	path := filepath.Join(t.TempDir(), "logs", "crash.log")
	raw := "panic during push https://alice:pw123@example.com/repo.git with token crash-secret-token-99\n"

	if err := app.WriteCrashLog(path, raw); err != nil {
		t.Fatalf("WriteCrashLog failed: %v", err)
	}
	gotBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%q): %v", path, err)
	}
	got := string(gotBytes)
	if strings.Contains(got, "crash-secret-token-99") || strings.Contains(got, "alice:pw123") {
		t.Fatalf("crash.log leaked secret or URL creds: %q", got)
	}
	if !strings.Contains(got, "https://***@example.com/repo.git") || !strings.Contains(got, "with token ***") {
		t.Fatalf("unexpected crash.log contents: %q", got)
	}
}

func TestCrashLogLifecycle_ReadDismissAndBuildGitHubIssueURL(t *testing.T) {
	app.RegisterCrashSecret("issue-url-secret-token")
	path := filepath.Join(t.TempDir(), "crash.log")

	// Missing file returns empty text without error.
	got, err := app.ReadPendingCrashLog(path)
	if err != nil || got != "" {
		t.Fatalf("ReadPendingCrashLog(missing) = (%q, %v), want empty nil", got, err)
	}

	// Whitespace-only file is treated as empty.
	if err := os.WriteFile(path, []byte("   \n\t "), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := app.ReadPendingCrashLog(path); err != nil || got != "" {
		t.Fatalf("ReadPendingCrashLog(blank) = (%q, %v), want empty nil", got, err)
	}

	// Valid crash log with secret & >8 KiB payload is redacted on read and truncated in URL.
	longCrash := "panic: https://bob:superpw@git.example.com/team/repo.git token=issue-url-secret-token\n" +
		strings.Repeat("goroutine frame\n", 600)
	if err := app.WriteCrashLog(path, longCrash); err != nil {
		t.Fatal(err)
	}
	readBack, err := app.ReadPendingCrashLog(path)
	if err != nil {
		t.Fatalf("ReadPendingCrashLog(valid): %v", err)
	}
	if strings.Contains(readBack, "issue-url-secret-token") || strings.Contains(readBack, "bob:superpw") {
		t.Fatalf("ReadPendingCrashLog leaked secret: %q", readBack)
	}

	issueURL := app.BuildGitHubIssueURL("", "v0.1.0", "linux", "amd64", longCrash)
	parsed, err := url.Parse(issueURL)
	if err != nil {
		t.Fatalf("url.Parse(%q): %v", issueURL, err)
	}
	if parsed.Scheme != "https" || parsed.Host != "github.com" || parsed.Path != "/M1n-74316D65/jj-cliente/issues/new" {
		t.Fatalf("unexpected GitHub issue base URL: %s", parsed.String())
	}
	body := parsed.Query().Get("body")
	if strings.Contains(body, "issue-url-secret-token") || strings.Contains(body, "bob:superpw") {
		t.Fatalf("GitHub issue URL leaked secret/creds: %q", body)
	}
	if !strings.Contains(body, "... [truncated]") {
		t.Fatalf("expected truncated marker in issue body, len=%d", len(body))
	}

	// Dismiss removes crash.log and is idempotent.
	if err := app.DismissCrashLog(path); err != nil {
		t.Fatalf("DismissCrashLog: %v", err)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("expected %s to be deleted after dismiss, got err=%v", path, statErr)
	}
	if err := app.DismissCrashLog(path); err != nil {
		t.Fatalf("second DismissCrashLog should succeed: %v", err)
	}
}
