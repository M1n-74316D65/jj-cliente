package app_test

import (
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
