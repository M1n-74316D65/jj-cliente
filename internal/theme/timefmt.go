package theme

import (
	"fmt"
	"strings"
	"time"
)

var jjTimeLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02 15:04:05.999999999 -07:00",
	"2006-01-02 15:04:05 -07:00",
	"2006-01-02 15:04:05.999999999 Z07:00",
	"2006-01-02 15:04:05 Z07:00",
}

// ParseTimestamp parses a Jujutsu RFC3339 or spaced-offset timestamp string.
func ParseTimestamp(raw string) (time.Time, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, false
	}
	for _, layout := range jjTimeLayouts {
		if t, err := time.Parse(layout, trimmed); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// FormatRelativeTime formats a Jujutsu timestamp into a compact age string
// (e.g. "now", "12m", "3h", "4d", "Dec 10", "Dec 2024") relative to now.
// Returns "" if raw is empty or unparseable.
func FormatRelativeTime(raw string, now time.Time) string {
	t, ok := ParseTimestamp(raw)
	if !ok {
		return ""
	}
	d := now.Sub(t)
	if d < 0 {
		if -d < 2*time.Minute {
			return "now"
		}
		return t.Local().Format("Jan 2")
	}
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	case t.Year() == now.Year():
		return t.Local().Format("Jan 2")
	default:
		return t.Local().Format("Jan 2006")
	}
}

// FormatReadableTime formats a Jujutsu timestamp into a compact human-readable
// local date/time ("Dec 10, 2026 · 02:11"), falling back to raw if unparseable.
func FormatReadableTime(raw string) string {
	t, ok := ParseTimestamp(raw)
	if !ok {
		return strings.TrimSpace(raw)
	}
	return t.Local().Format("Jan 2, 2006 · 15:04")
}
