package theme

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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

func TestSurfaceAndTextContrastWCAGAA(t *testing.T) {
	surfaces := []struct {
		name string
		bg   ColorPair
	}{
		{"CanvasBG", CanvasBGPair},
		{"ChromeBG", ChromeBGPair},
		{"SurfaceBG", SurfaceBGPair},
		{"InsetBG", InsetBGPair},
		{"RowSelectedBG", RowSelectedBGPair},
		{"RowHoverBG", RowHoverBGPair},
		{"WorkingCopyBG", WorkingCopyBGPair},
	}
	textRoles := []struct {
		name string
		fg   ColorPair
	}{
		{"TextPrimary", TextPrimaryPair},
		{"TextMuted", TextMutedPair},
		{"AccentLink", AccentLinkPair},
		{"ChangeIDPrefix", ChangeIDPrefixPair},
		{"ChangeIDRest", ChangeIDRestPair},
	}

	for _, surf := range surfaces {
		for _, role := range textRoles {
			lightRatio := contrastRatio(t, role.fg.Light, surf.bg.Light)
			if lightRatio < 4.5 {
				t.Errorf("%s on %s light contrast %.2f (%s on %s) < 4.5",
					role.name, surf.name, lightRatio, role.fg.Light, surf.bg.Light)
			}
			darkRatio := contrastRatio(t, role.fg.Dark, surf.bg.Dark)
			if darkRatio < 4.5 {
				t.Errorf("%s on %s dark contrast %.2f (%s on %s) < 4.5",
					role.name, surf.name, darkRatio, role.fg.Dark, surf.bg.Dark)
			}
		}
	}

	accentFills := []struct {
		name string
		bg   ColorPair
	}{
		{"Accent", AccentPair},
		{"AccentHover", AccentHoverPair},
		{"AccentPressed", AccentPressedPair},
	}
	for _, fill := range accentFills {
		if r := contrastRatio(t, AccentTextPair.Light, fill.bg.Light); r < 4.5 {
			t.Errorf("AccentText on %s light contrast %.2f < 4.5", fill.name, r)
		}
		if r := contrastRatio(t, AccentTextPair.Dark, fill.bg.Dark); r < 4.5 {
			t.Errorf("AccentText on %s dark contrast %.2f < 4.5", fill.name, r)
		}
	}

	for _, pair := range DiffSemanticPairs {
		if r := contrastRatio(t, pair.FG.Light, pair.BG.Light); r < 4.5 {
			t.Errorf("%s light contrast %.2f (%s on %s) < 4.5", pair.Name, r, pair.FG.Light, pair.BG.Light)
		}
		if r := contrastRatio(t, pair.FG.Dark, pair.BG.Dark); r < 4.5 {
			t.Errorf("%s dark contrast %.2f (%s on %s) < 4.5", pair.Name, r, pair.FG.Dark, pair.BG.Dark)
		}
	}
}

func TestAccentGraphicsContrast(t *testing.T) {
	surfaces := []struct {
		name string
		bg   ColorPair
	}{
		{"CanvasBG", CanvasBGPair},
		{"SurfaceBG", SurfaceBGPair},
	}
	for _, surf := range surfaces {
		if r := contrastRatio(t, AccentPair.Light, surf.bg.Light); r < 3.0 {
			t.Errorf("Accent vs %s light contrast %.2f < 3.0", surf.name, r)
		}
		if r := contrastRatio(t, AccentPair.Dark, surf.bg.Dark); r < 3.0 {
			t.Errorf("Accent vs %s dark contrast %.2f < 3.0", surf.name, r)
		}
	}
}

func TestResolveUIThemePreferences(t *testing.T) {
	light := ResolveUITheme(false, ui.Preferences{})
	if light.Dark {
		t.Fatal("expected light theme Dark=false")
	}
	if light.Radius != RadiusMD || light.FontSize != TextBase || light.Spacing != Space1 {
		t.Fatalf("unexpected light metrics: radius=%v fontSize=%v spacing=%v",
			light.Radius, light.FontSize, light.Spacing)
	}

	dark := ResolveUITheme(true, ui.Preferences{TextScale: 1.25})
	if !dark.Dark {
		t.Fatal("expected dark theme Dark=true")
	}
	if dark.FontSize <= TextBase {
		t.Fatalf("expected TextScale=1.25 to increase FontSize beyond %v, got %v", TextBase, dark.FontSize)
	}
	if dark.Accent != s.Hex(AccentPair.Dark) {
		t.Fatalf("expected calibrated dark accent preserved, got %v", dark.Accent)
	}

	hc := ResolveUITheme(false, ui.Preferences{HighContrast: true})
	if hc == nil {
		t.Fatal("expected non-nil high contrast theme")
	}
}

func TestRootHeadlessLightAndDark(t *testing.T) {
	ui.TakeTurn(t)
	var observedDark bool
	var observedRadius float32

	view := func() {
		Root(func() {
			ui.Column().Style(ChromeTopBar).Children(func() {
				ui.Text("jj-cliente").Style(HeadingMD)
				ui.Text("⌘K").Style(KeycapStyle)
				ui.Effect(func() {
					th := ui.Current().Theme()
					observedDark = th.Dark
					observedRadius = th.Radius
				})
			})
		})
	}

	tt := ui.NewTesterWith(view, 640, 200, ui.TesterOptions{Dark: false})
	tt.Frame()
	if observedDark {
		t.Fatal("expected observedDark=false initially")
	}
	if observedRadius != RadiusMD {
		t.Fatalf("expected observedRadius=%v, got %v", RadiusMD, observedRadius)
	}

	tt.SetDark(true)
	tt.Frame()
	if !observedDark {
		t.Fatal("expected theme.Root to reactively switch to DarkUITheme on SetDark(true)")
	}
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
		t.Fatal("expected settled view with FrameRequested() == false")
	}
}
