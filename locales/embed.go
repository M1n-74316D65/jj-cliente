// Package locales embeds jj-cliente's ARB-style JSON translation catalogs.
package locales

import "embed"

// FS holds embedded locale catalogs (en.json, es.json).
//
//go:embed *.json
var FS embed.FS
