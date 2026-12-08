package jj

import "strings"

const hexDigits = "0123456789abcdef"

// FormatTOMLString formats s as a TOML 1.0 basic string ("..."), escaping
// backslashes, double quotes, short control escapes (\b, \t, \n, \f, \r),
// and remaining ASCII control characters (< 0x20 or 0x7f) via \u00xx
// without HTML-escaping characters such as <, >, or &.
func FormatTOMLString(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\b':
			b.WriteString(`\b`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if r < 0x20 || r == 0x7f {
				b.WriteString(`\u00`)
				b.WriteByte(hexDigits[r>>4])
				b.WriteByte(hexDigits[r&0x0f])
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// FormatTOMLArray formats items as a TOML array of basic strings: ["...","..."].
func FormatTOMLArray(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	var b strings.Builder
	b.WriteByte('[')
	for i, item := range items {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(FormatTOMLString(item))
	}
	b.WriteByte(']')
	return b.String()
}

// ConfigKV returns jj CLI arguments for a raw TOML literal config override.
func ConfigKV(key, tomlLiteral string) []string {
	return []string{"--config", key + "=" + tomlLiteral}
}

// ConfigStringArgs returns jj CLI arguments setting key to rawValue as a TOML basic string.
func ConfigStringArgs(key, rawValue string) []string {
	return ConfigKV(key, FormatTOMLString(rawValue))
}

// ConfigArrayArgs returns jj CLI arguments setting key to rawValues as a TOML string array.
func ConfigArrayArgs(key string, rawValues []string) []string {
	return ConfigKV(key, FormatTOMLArray(rawValues))
}
