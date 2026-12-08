// Package jj provides jj-cliente's pure-Go Jujutsu (jj) CLI backend,
// including strict TOML config serialization, jj >= 0.48.0 semver gating,
// workspace and colocated .git layout resolution, untrusted repository checks,
// subprocess execution, templates, parsers, and error classification.
//
// This package must never import github.com/egoist/mygo.
package jj
