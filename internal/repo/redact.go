package repo

import (
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
)

var urlCredRe = regexp.MustCompile(`((?:https?|ssh)://)([^/\s:@]+:[^/\s@]+)@`)

// Redactor scrubs URL-embedded credentials and registered secrets (tokens,
// passwords, passphrases) from log lines, argv slices, and crash output.
type Redactor struct {
	mu      sync.RWMutex
	secrets map[string]struct{}
	sorted  []string
}

// NewRedactor constructs an empty thread-safe Redactor.
func NewRedactor() *Redactor {
	return &Redactor{
		secrets: make(map[string]struct{}),
	}
}

// Register adds secret to the redaction set. Short answers ("y", "n") and
// SSH host-key confirmations ("yes", "no") are ignored so normal text is not corrupted.
func (r *Redactor) Register(secret string) {
	if r == nil {
		return
	}
	trimmed := strings.TrimSuffix(strings.TrimSuffix(secret, "\n"), "\r")
	if utf8.RuneCountInString(trimmed) < 2 {
		return
	}
	lower := strings.ToLower(strings.TrimSpace(trimmed))
	if lower == "yes" || lower == "no" {
		return
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.secrets == nil {
		r.secrets = make(map[string]struct{})
	}
	if _, exists := r.secrets[trimmed]; exists {
		return
	}
	r.secrets[trimmed] = struct{}{}
	r.rebuildLocked()
}

func (r *Redactor) rebuildLocked() {
	list := make([]string, 0, len(r.secrets))
	for sec := range r.secrets {
		list = append(list, sec)
	}
	sort.Slice(list, func(i, j int) bool {
		if len(list[i]) != len(list[j]) {
			return len(list[i]) > len(list[j])
		}
		return list[i] < list[j]
	})
	r.sorted = list
}

// Redact replaces URL credentials and any registered secret literals in s with "***".
func (r *Redactor) Redact(s string) string {
	if s == "" {
		return s
	}
	out := redactURLCreds(s)
	if r == nil {
		return out
	}

	r.mu.RLock()
	list := r.sorted
	r.mu.RUnlock()

	for _, sec := range list {
		if sec == "" {
			continue
		}
		out = strings.ReplaceAll(out, sec, "***")
	}
	return out
}

// RedactArgs returns a redacted copy of args without mutating the input slice.
func (r *Redactor) RedactArgs(args []string) []string {
	if len(args) == 0 {
		return nil
	}
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = r.Redact(a)
	}
	return out
}

// RedactString scrubs URL credentials and any provided extraSecrets from s.
func RedactString(s string, extraSecrets ...string) string {
	if len(extraSecrets) == 0 {
		return redactURLCreds(s)
	}
	r := NewRedactor()
	for _, sec := range extraSecrets {
		r.Register(sec)
	}
	return r.Redact(s)
}

func redactURLCreds(s string) string {
	return urlCredRe.ReplaceAllString(s, `${1}***@`)
}
