package theme

import (
	"testing"
	"time"
)

func TestFormatRelativeTime(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

	cases := []struct {
		raw  string
		want string
	}{
		{"", ""},
		{"not-a-date", ""},
		{"2026-12-13T11:59:30Z", "now"},
		{"2026-12-13T11:45:00Z", "15m"},
		{"2026-12-13T09:00:00Z", "3h"},
		{"2026-12-10T12:00:00Z", "3d"},
		{"2026-10-01T12:00:00Z", "Oct 1"},
		{"2024-06-01T12:00:00Z", "Jun 2024"},
	}

	for _, tc := range cases {
		got := FormatRelativeTime(tc.raw, now)
		if got != tc.want {
			t.Errorf("FormatRelativeTime(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestFormatReadableTime(t *testing.T) {
	got := FormatReadableTime("2026-12-10T02:11:09+00:00")
	if got == "" || got == "2026-12-10T02:11:09+00:00" {
		t.Fatalf("expected human-readable formatted timestamp, got %q", got)
	}
	if FormatReadableTime("raw-fallback") != "raw-fallback" {
		t.Fatalf("expected unparseable timestamp to fall back unchanged")
	}
}
