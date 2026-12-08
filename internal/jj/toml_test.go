package jj_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func TestFormatTOMLString(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "empty",
			in:   "",
			want: `""`,
		},
		{
			name: "windows_path",
			in:   `C:\Users\Alice\jj-cliente.exe`,
			want: `"C:\\Users\\Alice\\jj-cliente.exe"`,
		},
		{
			name: "quotes_newlines_tabs_no_html_escape",
			in:   "a\"b\n\t<>&",
			want: `"a\"b\n\t<>&"`,
		},
		{
			name: "short_escapes",
			in:   "\b\t\n\f\r\"\\",
			want: `"\b\t\n\f\r\"\\"`,
		},
		{
			name: "control_chars_and_del",
			in:   "\x00\x01\x0b\x1b\x1f\x7f",
			want: `"\u0000\u0001\u000b\u001b\u001f\u007f"`,
		},
		{
			name: "unicode_literal",
			in:   "héllo 世界 🚀",
			want: `"héllo 世界 🚀"`,
		},
		{
			name: "invalid_utf8_replaced",
			in:   "bad\xffutf8",
			want: "\"bad\ufffdutf8\"",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := jj.FormatTOMLString(tc.in)
			if got != tc.want {
				t.Fatalf("FormatTOMLString(%q) = %s, want %s", tc.in, got, tc.want)
			}
			if !utf8.ValidString(got) {
				t.Fatalf("FormatTOMLString(%q) produced invalid UTF-8: %q", tc.in, got)
			}
		})
	}

	t.Run("all_ascii_control_chars", func(t *testing.T) {
		expectedShort := map[byte]string{
			'\b': `\b`,
			'\t': `\t`,
			'\n': `\n`,
			'\f': `\f`,
			'\r': `\r`,
		}
		for b := byte(0); b <= 0x1f; b++ {
			got := jj.FormatTOMLString(string([]byte{b}))
			want, ok := expectedShort[b]
			if !ok {
				want = `\u00` + string([]byte{"0123456789abcdef"[b>>4], "0123456789abcdef"[b&0x0f]})
			}
			if got != `"`+want+`"` {
				t.Fatalf("FormatTOMLString(0x%02x) = %s, want %q", b, got, `"`+want+`"`)
			}
		}
		if got := jj.FormatTOMLString("\x7f"); got != `"\u007f"` {
			t.Fatalf("FormatTOMLString(0x7f) = %s, want %q", got, `"\u007f"`)
		}
	})
}

func TestFormatTOMLArray(t *testing.T) {
	tests := []struct {
		name  string
		items []string
		want  string
	}{
		{
			name:  "nil",
			items: nil,
			want:  `[]`,
		},
		{
			name:  "empty",
			items: []string{},
			want:  `[]`,
		},
		{
			name:  "tool_args",
			items: []string{"--jj-tool", "diff-dump", "$left", "$right"},
			want:  `["--jj-tool","diff-dump","$left","$right"]`,
		},
		{
			name:  "escaped_items",
			items: []string{`C:\Dir\a "b".exe`, "a\nb\t<>&"},
			want:  `["C:\\Dir\\a \"b\".exe","a\nb\t<>&"]`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := jj.FormatTOMLArray(tc.items)
			if got != tc.want {
				t.Fatalf("FormatTOMLArray(%#v) = %s, want %s", tc.items, got, tc.want)
			}
		})
	}
}

func TestConfigArgsTOML(t *testing.T) {
	if got, want := jj.ConfigKV("ui.log-word-wrap", "false"), []string{"--config", "ui.log-word-wrap=false"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ConfigKV = %#v, want %#v", got, want)
	}
	if got, want := jj.ConfigStringArgs("ui.editor", `C:\Dir\a "b".exe`), []string{"--config", `ui.editor="C:\\Dir\\a \"b\".exe"`}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ConfigStringArgs = %#v, want %#v", got, want)
	}
	if got, want := jj.ConfigArrayArgs("ui.editor", []string{`C:\Bin\ed.exe`, "--wait", "a<b>&c"}), []string{"--config", `ui.editor=["C:\\Bin\\ed.exe","--wait","a<b>&c"]`}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ConfigArrayArgs = %#v, want %#v", got, want)
	}
}

func TestConfigArgsTOML_RealJJ(t *testing.T) {
	jjBin, err := exec.LookPath("jj")
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("jj binary required on PATH in CI: %v", err)
		}
		t.Skipf("jj binary not found on PATH: %v", err)
	}

	emptyCfg := filepath.Join(t.TempDir(), "empty.toml")
	if err := os.WriteFile(emptyCfg, nil, 0o600); err != nil {
		t.Fatalf("write empty config: %v", err)
	}
	t.Setenv("JJ_CONFIG", emptyCfg)

	stringCases := []string{
		`C:\Dir\a "b".exe`,
		"a\"b\n\t<>&",
		"line1\r\nline2\b\f\x00\x01\x1f\x7f🚀",
		"",
	}
	for _, raw := range stringCases {
		args := append([]string{"config", "get", "ui.editor"}, jj.ConfigStringArgs("ui.editor", raw)...)
		var stdout, stderr bytes.Buffer
		cmd := exec.CommandContext(t.Context(), jjBin, args...)
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("jj config get failed for %q: %v\nstderr: %s", raw, err, stderr.String())
		}
		if strings.Contains(stderr.String(), "TOML parse error") {
			t.Fatalf("unexpected TOML parse error for %q: %s", raw, stderr.String())
		}
		got := strings.TrimSuffix(stdout.String(), "\n")
		if got != raw {
			t.Fatalf("jj config get round-trip mismatch: got %q, want %q", got, raw)
		}
	}

	arrArgs := append([]string{"config", "list", "ui.editor"}, jj.ConfigArrayArgs("ui.editor", []string{`C:\Dir\a "b".exe`, "arg\t<>&"})...)
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(t.Context(), jjBin, arrArgs...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("jj config list failed for array: %v\nstderr: %s", err, stderr.String())
	}
	if strings.Contains(stderr.String(), "TOML parse error") {
		t.Fatalf("unexpected TOML parse error for array: %s", stderr.String())
	}
}
