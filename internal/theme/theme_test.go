package theme

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

func parseHexRGB(t *testing.T, hex string) (r, g, b float64) {
	t.Helper()
	clean := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(clean) != 6 {
		t.Fatalf("expected 6-digit hex color, got %q", hex)
	}
	rv, err := strconv.ParseUint(clean[0:2], 16, 8)
	if err != nil {
		t.Fatalf("parse red channel %q: %v", hex, err)
	}
	gv, err := strconv.ParseUint(clean[2:4], 16, 8)
	if err != nil {
		t.Fatalf("parse green channel %q: %v", hex, err)
	}
	bv, err := strconv.ParseUint(clean[4:6], 16, 8)
	if err != nil {
		t.Fatalf("parse blue channel %q: %v", hex, err)
	}
	return float64(rv) / 255.0, float64(gv) / 255.0, float64(bv) / 255.0
}

func linearizeChannel(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func relativeLuminance(t *testing.T, hex string) float64 {
	t.Helper()
	r, g, b := parseHexRGB(t, hex)
	return 0.2126*linearizeChannel(r) + 0.7152*linearizeChannel(g) + 0.0722*linearizeChannel(b)
}

func contrastRatio(t *testing.T, fgHex, bgHex string) float64 {
	t.Helper()
	l1 := relativeLuminance(t, fgHex)
	l2 := relativeLuminance(t, bgHex)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func TestSemanticColorsMeetWCAGAA(t *testing.T) {
	for _, pair := range SemanticPairs {
		lightRatio := contrastRatio(t, pair.FG.Light, pair.BG.Light)
		if lightRatio < 4.5 {
			t.Errorf("%s light contrast ratio %.2f (%s on %s) < 4.5",
				pair.Name, lightRatio, pair.FG.Light, pair.BG.Light)
		}
		darkRatio := contrastRatio(t, pair.FG.Dark, pair.BG.Dark)
		if darkRatio < 4.5 {
			t.Errorf("%s dark contrast ratio %.2f (%s on %s) < 4.5",
				pair.Name, darkRatio, pair.FG.Dark, pair.BG.Dark)
		}
	}
}

func TestLaneColorsMeetUIGraphicsContrast(t *testing.T) {
	const (
		lightSurface = "#ffffff"
		darkSurface  = "#18181b"
	)
	for i, p := range LaneColorPairs {
		lightRatio := contrastRatio(t, p.Light, lightSurface)
		if lightRatio < 3.0 {
			t.Errorf("lane %d light contrast %.2f (%s vs %s) < 3.0", i, lightRatio, p.Light, lightSurface)
		}
		darkRatio := contrastRatio(t, p.Dark, darkSurface)
		if darkRatio < 3.0 {
			t.Errorf("lane %d dark contrast %.2f (%s vs %s) < 3.0", i, darkRatio, p.Dark, darkSurface)
		}
	}
}

func TestNormalizeAndApplySource(t *testing.T) {
	var applied []mygo.ThemeSource
	applyMu.Lock()
	prevHook := onApplySource
	onApplySource = func(src mygo.ThemeSource) {
		applied = append(applied, src)
	}
	applyMu.Unlock()
	t.Cleanup(func() {
		applyMu.Lock()
		onApplySource = prevHook
		activeMode = "system"
		applyMu.Unlock()
	})

	cases := []struct {
		in   string
		want string
		src  mygo.ThemeSource
	}{
		{"light", "light", mygo.ThemeLight},
		{" DARK ", "dark", mygo.ThemeDark},
		{"system", "system", mygo.ThemeSystem},
		{"unknown", "system", mygo.ThemeSystem},
		{"", "system", mygo.ThemeSystem},
	}
	for i, tc := range cases {
		if got := NormalizeMode(tc.in); got != tc.want {
			t.Errorf("NormalizeMode(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if got := ThemeSourceFor(tc.in); got != tc.src {
			t.Errorf("ThemeSourceFor(%q) = %q, want %q", tc.in, got, tc.src)
		}
		ApplySource(tc.in)
		if got := ActiveMode(); got != tc.want {
			t.Errorf("ActiveMode() after ApplySource(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if applied[i] != tc.src {
			t.Errorf("hook saw %q, want %q", applied[i], tc.src)
		}
	}
}
