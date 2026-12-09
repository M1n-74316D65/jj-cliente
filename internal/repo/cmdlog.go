// Package repo manages per-repository Jujutsu read/stream execution, LRU diff
// caching, workspace/git file watchers, and command logging.
package repo

import (
	"sync"
	"time"
)

const defaultCommandLogCapacity = 500

// CommandEntry records a single jj invocation executed on behalf of a repository.
type CommandEntry struct {
	Timestamp time.Time
	Command   string
	Args      []string
	Duration  time.Duration
	ExitCode  int
	Stderr    string
	IsWrite   bool
}

// CommandLog is a bounded, thread-safe ring buffer of recent jj invocations.
type CommandLog struct {
	mu       sync.RWMutex
	cap      int
	entries  []CommandEntry
	onUpdate func()
	redactor *Redactor
}

// NewCommandLog creates a CommandLog retaining up to capacity entries (default 500).
func NewCommandLog(capacity int) *CommandLog {
	if capacity <= 0 {
		capacity = defaultCommandLogCapacity
	}
	return &CommandLog{
		cap:      capacity,
		redactor: NewRedactor(),
	}
}

// RegisterSecret registers a sensitive value to be redacted from all logged commands and stderr.
func (l *CommandLog) RegisterSecret(secret string) {
	if l == nil || l.redactor == nil {
		return
	}
	l.redactor.Register(secret)
}

// Redact scrubs registered secrets and URL-embedded credentials from s.
func (l *CommandLog) Redact(s string) string {
	if l == nil {
		return redactURLCreds(s)
	}
	return l.redactor.Redact(s)
}

// SetOnUpdate registers a callback invoked outside the lock whenever entries change.
func (l *CommandLog) SetOnUpdate(fn func()) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.onUpdate = fn
	l.mu.Unlock()
}

// Add appends e to the log after redacting secrets, evicting the oldest entries past capacity.
func (l *CommandLog) Add(e CommandEntry) {
	if l == nil {
		return
	}
	if l.redactor != nil {
		e.Command = l.redactor.Redact(e.Command)
		e.Args = l.redactor.RedactArgs(e.Args)
		e.Stderr = l.redactor.Redact(e.Stderr)
	} else {
		e.Command = redactURLCreds(e.Command)
		e.Args = append([]string(nil), e.Args...)
		e.Stderr = redactURLCreds(e.Stderr)
	}
	l.mu.Lock()
	if len(l.entries) >= l.cap {
		drop := len(l.entries) - l.cap + 1
		copy(l.entries, l.entries[drop:])
		l.entries = l.entries[:len(l.entries)-drop]
	}
	l.entries = append(l.entries, e)
	cb := l.onUpdate
	l.mu.Unlock()

	if cb != nil {
		cb()
	}
}

// Entries returns a newest-last snapshot copy of recorded commands.
func (l *CommandLog) Entries() []CommandEntry {
	if l == nil {
		return nil
	}
	l.mu.RLock()
	out := make([]CommandEntry, len(l.entries))
	for i, e := range l.entries {
		e.Args = append([]string(nil), e.Args...)
		out[i] = e
	}
	l.mu.RUnlock()
	return out
}

// Clear removes all recorded entries.
func (l *CommandLog) Clear() {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.entries = nil
	cb := l.onUpdate
	l.mu.Unlock()

	if cb != nil {
		cb()
	}
}
