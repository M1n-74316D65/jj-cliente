package i18n_test

import (
	"encoding/json"
	"io/fs"
	"regexp"
	"slices"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/locales"
)

var placeholderRE = regexp.MustCompile(`\{([a-zA-Z0-9_]+)`)

func loadRawCatalog(t *testing.T, name string) map[string]string {
	t.Helper()
	b, err := fs.ReadFile(locales.FS, name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatalf("unmarshal %s: %v", name, err)
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		if len(k) > 0 && k[0] == '@' {
			continue
		}
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			t.Fatalf("%s key %q is not a JSON string: %v", name, k, err)
		}
		out[k] = s
	}
	return out
}

func extractPlaceholders(msg string) []string {
	matches := placeholderRE.FindAllStringSubmatch(msg, -1)
	seen := make(map[string]bool)
	var out []string
	for _, m := range matches {
		name := m[1]
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func TestCatalogKeyAndPlaceholderParity(t *testing.T) {
	en := loadRawCatalog(t, "en.json")
	es := loadRawCatalog(t, "es.json")

	if len(en) == 0 {
		t.Fatal("en.json is empty")
	}

	for k, enVal := range en {
		if enVal == "" {
			t.Errorf("en.json key %q is empty", k)
		}
		esVal, ok := es[k]
		if !ok {
			t.Errorf("es.json is missing key %q (present in en.json)", k)
			continue
		}
		if esVal == "" {
			t.Errorf("es.json key %q is empty", k)
		}
		enPH := extractPlaceholders(enVal)
		esPH := extractPlaceholders(esVal)
		if !slices.Equal(enPH, esPH) {
			t.Errorf("placeholder mismatch for key %q: en=%v es=%v", k, enPH, esPH)
		}
		// Ensure catalog formats without falling back to the raw key.
		if formatted := i18n.FormatIn("es", k, map[string]any{
			"count": 2,
			"index": 1,
			"opId":  "op123",
			"path":  "a.txt",
			"err":   "boom",
			"label": "Edit",
			"sides": "2 lados",
			"from":  "aaaa",
			"to":    "bbbb",
			"id":    "kkkk",
		}); formatted == "" || formatted == k {
			t.Errorf("FormatIn(es, %q) returned %q", k, formatted)
		}
	}

	for k := range es {
		if _, ok := en[k]; !ok {
			t.Errorf("es.json has extra key %q missing from en.json", k)
		}
	}

	enKeys, err := i18n.CatalogKeys("en")
	if err != nil {
		t.Fatalf("CatalogKeys(en): %v", err)
	}
	esKeys, err := i18n.CatalogKeys("es")
	if err != nil {
		t.Fatalf("CatalogKeys(es): %v", err)
	}
	if !slices.Equal(enKeys, esKeys) {
		t.Fatalf("CatalogKeys mismatch: len(en)=%d len(es)=%d", len(enKeys), len(esKeys))
	}
}

func TestICUPluralsAndLocaleNormalization(t *testing.T) {
	cases := []struct {
		tag  string
		want string
	}{
		{"en", "en"},
		{"en-US", "en"},
		{"es", "es"},
		{"es-MX", "es"},
		{"es_ES.UTF-8", "es"},
		{"fr-FR", "en"},
	}
	for _, tc := range cases {
		if got := i18n.Normalize(tc.tag); got != tc.want {
			t.Errorf("Normalize(%q) = %q, want %q", tc.tag, got, tc.want)
		}
	}

	for _, count := range []int{0, 1, 2, 5} {
		enLine := i18n.FormatIn("en", "annotate_header", map[string]any{"path": "foo.go", "count": count})
		esLine := i18n.FormatIn("es", "annotate_header", map[string]any{"path": "foo.go", "count": count})
		if enLine == "annotate_header" || esLine == "annotate_header" {
			t.Fatalf("plural formatting failed for count=%d: en=%q es=%q", count, enLine, esLine)
		}
		if count == 1 {
			if enLine != "Annotate: foo.go (1 line)" || esLine != "Anotar: foo.go (1 línea)" {
				t.Errorf("singular mismatch for count=1: en=%q es=%q", enLine, esLine)
			}
		} else {
			if enLine == "Annotate: foo.go (1 line)" || esLine == "Anotar: foo.go (1 línea)" {
				t.Errorf("plural mismatch for count=%d: en=%q es=%q", count, enLine, esLine)
			}
		}
	}

	t.Cleanup(func() { i18n.SetLocale("en") })
	i18n.SetLocale("es-AR")
	if got := i18n.CurrentPeek(); got != "es" {
		t.Fatalf("CurrentPeek() after SetLocale(es-AR) = %q, want es", got)
	}
	if got := i18n.TPeek("common_cancel"); got != "Cancelar" {
		t.Fatalf("TPeek(common.cancel) = %q, want Cancelar", got)
	}
}
