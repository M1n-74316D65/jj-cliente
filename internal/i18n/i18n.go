// Package i18n provides runtime en/es catalog lookup wrapped around MyGo's
// i18n.Catalog with reactive Locale updates and headless-safe SetLocale.
package i18n

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/egoist/mygo"
	mygoi18n "github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/locales"
)

// Supported language tags.
const (
	LangEnglish = "en"
	LangSpanish = "es"
)

var (
	// Locale holds the active BCP 47 tag ("en" or "es") and drives reactive
	// UI re-rendering when switched at runtime.
	Locale = ui.NewSignal(LangEnglish)

	catalog *mygoi18n.Catalog
)

func init() {
	c, err := mygoi18n.NewCatalog(locales.FS, LangEnglish)
	if err != nil {
		panic(fmt.Errorf("i18n: load embedded catalogs: %w", err))
	}
	catalog = c
	mygoi18n.Register(c)
}

// Normalize maps any BCP 47 or POSIX locale string to supported "en" or "es".
func Normalize(tag string) string {
	trimmed := strings.ToLower(strings.TrimSpace(tag))
	if trimmed == LangSpanish || strings.HasPrefix(trimmed, LangSpanish+"-") || strings.HasPrefix(trimmed, LangSpanish+"_") {
		return LangSpanish
	}
	return LangEnglish
}

// SetLocale updates the active application language reactively. When the MyGo
// runtime loop is active, it also synchronizes mygo.App.SetLocale without
// touching disk preferences during headless tests.
func SetLocale(tag string) {
	norm := Normalize(tag)
	Locale.Set(norm)
	if mygo.App.IsReady() {
		mygo.App.SetLocale(norm)
	}
}

// Current returns the reactive locale tag, tracking signal reads inside UI scopes.
func Current() string {
	return Normalize(Locale.Get())
}

// CurrentPeek returns the active locale tag without registering a reactive dependency.
func CurrentPeek() string {
	return Normalize(Locale.Peek())
}

// T formats key in the current reactive locale (calls Locale.Get).
// Only call T inside reactive UI callbacks/closures or dynamic blocks.
func T(key string) string {
	return formatForLocale(Current(), key, nil)
}

// Tf formats parameterized key with args in the current reactive locale (calls Locale.Get).
func Tf(key string, args map[string]any) string {
	return formatForLocale(Current(), key, args)
}

// TPeek formats key in the current locale without reactive tracking.
// Safe for DynamicOn bodies, ui.List rows, ContextMenu builders, and event handlers.
func TPeek(key string) string {
	return formatForLocale(CurrentPeek(), key, nil)
}

// TfPeek formats parameterized key with args without reactive tracking.
func TfPeek(key string, args map[string]any) string {
	return formatForLocale(CurrentPeek(), key, args)
}

// FormatIn renders key with optional args explicitly in locale tag.
func FormatIn(locale, key string, args map[string]any) string {
	return formatForLocale(Normalize(locale), key, args)
}

func formatForLocale(locale, key string, args map[string]any) string {
	if catalog == nil {
		return key
	}
	return catalog.Format(locale, key, args)
}

// Catalog returns the underlying registered MyGo i18n catalog.
func Catalog() *mygoi18n.Catalog {
	return catalog
}

// CatalogKeys returns sorted message keys loaded from `<lang>.json` (excluding `@` metadata).
func CatalogKeys(lang string) ([]string, error) {
	raw, err := fs.ReadFile(locales.FS, Normalize(lang)+".json")
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		if strings.HasPrefix(k, "@") {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys, nil
}
