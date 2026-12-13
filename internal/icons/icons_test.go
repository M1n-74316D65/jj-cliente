package icons

import (
	"image/color"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

func TestAllIconsValidAndSupported(t *testing.T) {
	entries := All()
	if len(entries) < 30 {
		t.Fatalf("expected at least 30 registered icons, got %d", len(entries))
	}
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if entry.Name == "" {
			t.Fatal("icon entry has empty name")
		}
		if seen[entry.Name] {
			t.Fatalf("duplicate icon name %q", entry.Name)
		}
		seen[entry.Name] = true
		if entry.SVG == nil {
			t.Fatalf("icon %q has nil SVG", entry.Name)
		}
		if unsupported := entry.SVG.Unsupported(); len(unsupported) > 0 {
			t.Errorf("icon %q has unsupported SVG features: %v", entry.Name, unsupported)
		}
		w, h := entry.SVG.Size()
		if w != 24 || h != 24 {
			t.Errorf("icon %q size = (%v, %v), want (24, 24)", entry.Name, w, h)
		}
	}
}

func TestAllIconsRasterize(t *testing.T) {
	ink := color.RGBA{R: 15, G: 20, B: 30, A: 255}
	for _, entry := range All() {
		img := entry.SVG.Image(16, 16, ink)
		if img == nil {
			t.Fatalf("icon %q rasterized to nil image", entry.Name)
		}
		nonEmpty := 0
		for i := 3; i < len(img.Pix); i += 4 {
			if img.Pix[i] > 0 {
				nonEmpty++
			}
		}
		if nonEmpty == 0 {
			t.Errorf("icon %q drew zero visible pixels at 16x16", entry.Name)
		}
	}
}

func TestIconsRenderInHeadlessTester(t *testing.T) {
	ui.TakeTurn(t)
	view := func() {
		theme.Root(func() {
			ui.Row().Style(s.Padding(theme.Space2), s.Gap(theme.Space2), s.Align(s.Center)).Children(func() {
				XS(Copy)
				SM(Fetch)
				MD(FolderGit)
				LG(AlertTriangle)
			})
		})
	}

	tt := ui.NewTester(view, 240, 64)
	tt.Frame()
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("expected 0 untracked reads, got %v", got)
	}
	if got := tt.OwnedWrites(); len(got) != 0 {
		t.Fatalf("expected 0 owned writes, got %v", got)
	}
	if got := tt.StaticEffects(); len(got) != 0 {
		t.Fatalf("expected 0 static effects, got %v", got)
	}
	if tt.FrameRequested() {
		t.Fatal("expected settled frame")
	}
	img := tt.Image()
	if img == nil || img.Bounds().Empty() {
		t.Fatal("expected non-empty rendered image")
	}
}
