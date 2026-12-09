package logview

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestComputeDropZone(t *testing.T) {
	const h = float32(60)
	cases := []struct {
		y, height float32
		want      DropZone
	}{
		{0, h, ZoneBefore},
		{19.9, h, ZoneBefore},
		{20, h, ZoneOnto},
		{30, h, ZoneOnto},
		{40, h, ZoneOnto},
		{40.1, h, ZoneAfter},
		{60, h, ZoneAfter},
		{10, 0, ZoneOnto},
	}
	for _, tc := range cases {
		if got := ComputeDropZone(tc.y, tc.height); got != tc.want {
			t.Fatalf("ComputeDropZone(%v, %v) = %v, want %v", tc.y, tc.height, got, tc.want)
		}
	}
}

func TestDropActionFromMods(t *testing.T) {
	if got := DropActionFromMods(0); got != DropRebaseRevision {
		t.Fatalf("mods=0 -> %v, want DropRebaseRevision", got)
	}
	if got := DropActionFromMods(ui.Shift); got != DropRebaseSource {
		t.Fatalf("mods=Shift -> %v, want DropRebaseSource", got)
	}
	if got := DropActionFromMods(ui.Alt); got != DropSquash {
		t.Fatalf("mods=Alt -> %v, want DropSquash", got)
	}
	if got := DropActionFromMods(ui.Alt | ui.Shift); got != DropSquash {
		t.Fatalf("mods=Alt|Shift -> %v, want DropSquash", got)
	}
}

func TestFormatDropCommand(t *testing.T) {
	p := DragPayload{CommitIDs: []string{"11111111"}, Label: "aaaa"}
	if got := FormatDropCommand(p, "11111111", "aaaa", ZoneOnto, DropRebaseRevision); got != "" {
		t.Fatalf("self-drop expected empty command, got %q", got)
	}
	cases := []struct {
		zone   DropZone
		action DropAction
		want   string
	}{
		{ZoneBefore, DropRebaseRevision, "jj rebase -r aaaa -B bbbb"},
		{ZoneOnto, DropRebaseRevision, "jj rebase -r aaaa -o bbbb"},
		{ZoneAfter, DropRebaseRevision, "jj rebase -r aaaa -A bbbb"},
		{ZoneBefore, DropRebaseSource, "jj rebase -s aaaa -B bbbb"},
		{ZoneOnto, DropRebaseSource, "jj rebase -s aaaa -o bbbb"},
		{ZoneAfter, DropRebaseSource, "jj rebase -s aaaa -A bbbb"},
		{ZoneOnto, DropSquash, "jj squash -f aaaa -t bbbb -u"},
	}
	for _, tc := range cases {
		got := FormatDropCommand(p, "22222222", "bbbb", tc.zone, tc.action)
		if got != tc.want {
			t.Fatalf("FormatDropCommand(%v, %v) = %q, want %q", tc.zone, tc.action, got, tc.want)
		}
	}
}
