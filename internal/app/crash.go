package app

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/M1n-74316D65/jj-cliente/internal/repo"
)

var crashRedactor = repo.NewRedactor()

// RegisterCrashSecret registers a sensitive value to be scrubbed from crash logs.
func RegisterCrashSecret(secret string) {
	crashRedactor.Register(secret)
}

// RedactCrashOutput scrubs registered secrets and URL credentials from content.
func RedactCrashOutput(content string) string {
	return crashRedactor.Redact(content)
}

// DefaultCrashLogPath returns the per-user crash log file path.
func DefaultCrashLogPath() string {
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		return filepath.Join(cfgDir, "jj-cliente", "crash.log")
	}
	return filepath.Join(os.TempDir(), "jj-cliente-crash.log")
}

// WriteCrashLog writes redacted crash output to path with 0600 permissions.
func WriteCrashLog(path, content string) error {
	if path == "" {
		path = DefaultCrashLogPath()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create crash log dir: %w", err)
	}
	redacted := RedactCrashOutput(content)
	return os.WriteFile(path, []byte(redacted), 0o600)
}
