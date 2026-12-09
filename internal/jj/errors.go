package jj

import (
	"fmt"
	"sort"
	"strings"
)

// ErrorKind categorizes known Jujutsu (jj >= 0.48.0) and runner failure modes.
type ErrorKind int

const (
	ErrUnknown ErrorKind = iota
	ErrStaleWorkingCopy
	ErrImmutable
	ErrRevset
	ErrDivergent
	ErrEmptyDescriptionPush
	ErrPartialResolveCancel
	ErrUnchangedResolveOutput
	ErrAuthRequired
	ErrReadOnlyAtOp
)

// String returns the symbolic name of k.
func (k ErrorKind) String() string {
	switch k {
	case ErrUnknown:
		return "ErrUnknown"
	case ErrStaleWorkingCopy:
		return "ErrStaleWorkingCopy"
	case ErrImmutable:
		return "ErrImmutable"
	case ErrRevset:
		return "ErrRevset"
	case ErrDivergent:
		return "ErrDivergent"
	case ErrEmptyDescriptionPush:
		return "ErrEmptyDescriptionPush"
	case ErrPartialResolveCancel:
		return "ErrPartialResolveCancel"
	case ErrUnchangedResolveOutput:
		return "ErrUnchangedResolveOutput"
	case ErrAuthRequired:
		return "ErrAuthRequired"
	case ErrReadOnlyAtOp:
		return "ErrReadOnlyAtOp"
	default:
		return fmt.Sprintf("ErrorKind(%d)", int(k))
	}
}

// CLIError captures a failed or locally blocked jj CLI invocation.
type CLIError struct {
	Kind     ErrorKind
	Args     []string
	ExitCode int
	Stderr   string
}

// Error implements error.
func (e *CLIError) Error() string {
	if e == nil {
		return ""
	}
	msg := strings.TrimSpace(e.Stderr)
	if msg == "" && e.Kind == ErrReadOnlyAtOp {
		msg = "write operations are disabled in read-only --at-op mode"
	}
	if msg != "" {
		return fmt.Sprintf("jj (%s, exit %d): %s", e.Kind, e.ExitCode, msg)
	}
	return fmt.Sprintf("jj (%s, exit %d)", e.Kind, e.ExitCode)
}

// WarningKind categorizes non-fatal Jujutsu warnings emitted on stderr (often with exit 0).
type WarningKind int

const (
	WarnConcurrentOp WarningKind = iota
	WarnSnapshotRefusedSize
	WarnBookmarkConflict
	WarnNothingToDescribe
	WarnBookmarkBackwards
)

// String returns the symbolic name of w.
func (w WarningKind) String() string {
	switch w {
	case WarnConcurrentOp:
		return "WarnConcurrentOp"
	case WarnSnapshotRefusedSize:
		return "WarnSnapshotRefusedSize"
	case WarnBookmarkConflict:
		return "WarnBookmarkConflict"
	case WarnNothingToDescribe:
		return "WarnNothingToDescribe"
	case WarnBookmarkBackwards:
		return "WarnBookmarkBackwards"
	default:
		return fmt.Sprintf("WarningKind(%d)", int(w))
	}
}

// ClassifyError maps a jj CLI exit code and stderr output into a typed *CLIError.
func ClassifyError(args []string, code int, stderr string) *CLIError {
	return &CLIError{
		Kind:     classifyErrorKind(stderr),
		Args:     append([]string(nil), args...),
		ExitCode: code,
		Stderr:   stderr,
	}
}

func classifyErrorKind(stderr string) ErrorKind {
	var nonHint strings.Builder
	for _, line := range strings.Split(stderr, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToLower(trimmed), "hint:") {
			continue
		}
		nonHint.WriteString(line)
		nonHint.WriteByte('\n')
	}
	lower := strings.ToLower(nonHint.String())
	switch {
	case strings.Contains(lower, "working copy is stale"):
		return ErrStaleWorkingCopy
	case (strings.Contains(lower, "revision ") && strings.Contains(lower, "doesn't exist")) ||
		strings.Contains(lower, "didn't resolve to any revisions") ||
		strings.Contains(lower, "failed to parse revset") ||
		strings.Contains(lower, "resolved to more than one revision"):
		return ErrRevset
	case strings.Contains(lower, "is divergent"):
		return ErrDivergent
	case strings.Contains(lower, "is immutable"):
		return ErrImmutable
	case strings.Contains(lower, "since it has no description"):
		return ErrEmptyDescriptionPush
	case strings.Contains(lower, "stopped due to error after resolving"):
		return ErrPartialResolveCancel
	case strings.Contains(lower, "output file is either unchanged or empty"):
		return ErrUnchangedResolveOutput
	case isAuthError(lower):
		return ErrAuthRequired
	default:
		return ErrUnknown
	}
}

func isAuthError(lower string) bool {
	patterns := []string{
		"authentication failed",
		"failed to authenticate",
		"authentication required",
		"could not read username",
		"could not read password",
		"terminal prompts disabled",
		"permission denied (publickey",
		"permission denied (password",
		"permission denied (keyboard-interactive",
		"host key verification failed",
		"http basic: access denied",
		"invalid username or",
	}
	for _, pat := range patterns {
		if strings.Contains(lower, pat) {
			return true
		}
	}
	return false
}

// ClassifyWarnings inspects stderr for known jj 0.48.0 non-fatal warning and
// hint messages, returning deduplicated WarningKind entries in order of appearance.
func ClassifyWarnings(stderr string) []WarningKind {
	if strings.TrimSpace(stderr) == "" {
		return nil
	}
	lower := strings.ToLower(stderr)

	type match struct {
		idx  int
		kind WarningKind
	}
	checks := []struct {
		pattern string
		kind    WarningKind
	}{
		{pattern: "concurrent modification detected", kind: WarnConcurrentOp},
		{pattern: "refused to snapshot", kind: WarnSnapshotRefusedSize},
		{pattern: "some bookmarks have conflicts", kind: WarnBookmarkConflict},
		{pattern: "no revisions to describe.", kind: WarnNothingToDescribe},
		{pattern: "moving bookmarks backwards or sideways", kind: WarnBookmarkBackwards},
	}

	var matches []match
	for _, c := range checks {
		if idx := strings.Index(lower, c.pattern); idx >= 0 {
			matches = append(matches, match{idx: idx, kind: c.kind})
		}
	}
	if len(matches) == 0 {
		return nil
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].idx == matches[j].idx {
			return matches[i].kind < matches[j].kind
		}
		return matches[i].idx < matches[j].idx
	})

	out := make([]WarningKind, len(matches))
	for i, m := range matches {
		out[i] = m.kind
	}
	return out
}
