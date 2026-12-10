package app

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/M1n-74316D65/jj-cliente/internal/repo"
)

const (
	// MaxCrashLogReadBytes caps reading an existing crash.log at startup.
	MaxCrashLogReadBytes int64 = 64 << 10
	// MaxCrashIssueBodyBytes bounds crash log text embedded into GitHub issue URLs.
	MaxCrashIssueBodyBytes = 4000
	// DefaultGitHubIssuesRepo identifies the upstream repository for opt-in issue filing.
	DefaultGitHubIssuesRepo = "M1n-74316D65/jj-cliente"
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

// ReadPendingCrashLog reads up to MaxCrashLogReadBytes from path and returns
// the redacted crash log text, or "" if no non-empty crash log exists.
func ReadPendingCrashLog(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		path = DefaultCrashLogPath()
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", fmt.Errorf("open crash log: %w", err)
	}
	defer f.Close()

	raw, err := io.ReadAll(io.LimitReader(f, MaxCrashLogReadBytes))
	if err != nil {
		return "", fmt.Errorf("read crash log: %w", err)
	}
	text := strings.TrimSpace(RedactCrashOutput(string(raw)))
	if text == "" {
		return "", nil
	}
	return text, nil
}

// DismissCrashLog removes path from disk, ignoring missing-file errors.
func DismissCrashLog(path string) error {
	if strings.TrimSpace(path) == "" {
		path = DefaultCrashLogPath()
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove crash log: %w", err)
	}
	return nil
}

// BuildGitHubIssueURL constructs a redacted, truncated GitHub new-issue URL for crashText.
func BuildGitHubIssueURL(repoSlug, appVersion, goOS, goArch, crashText string) string {
	slug := strings.TrimSpace(repoSlug)
	slug = strings.Trim(slug, "/")
	if slug == "" {
		slug = DefaultGitHubIssuesRepo
	}
	ver := strings.TrimSpace(appVersion)
	if ver == "" {
		ver = "v0.1.0"
	}
	osName := strings.TrimSpace(goOS)
	if osName == "" {
		osName = runtime.GOOS
	}
	archName := strings.TrimSpace(goArch)
	if archName == "" {
		archName = runtime.GOARCH
	}

	redacted := strings.TrimSpace(RedactCrashOutput(crashText))
	if len(redacted) > MaxCrashIssueBodyBytes {
		redacted = truncateUTF8(redacted, MaxCrashIssueBodyBytes) + "\n... [truncated]"
	}

	body := fmt.Sprintf("## Environment\n- jj-cliente: %s\n- Platform: %s/%s\n\n## Crash Log (redacted)\n```text\n%s\n```\n", ver, osName, archName, redacted)
	params := url.Values{}
	params.Set("title", fmt.Sprintf("Crash report (%s, %s/%s)", ver, osName, archName))
	params.Set("body", body)
	return "https://github.com/" + slug + "/issues/new?" + params.Encode()
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
