package jj

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// Version represents a parsed jj semantic version.
type Version struct {
	Major int
	Minor int
	Patch int
	Raw   string
}

// MinVersion is the minimum Jujutsu CLI version supported by jj-cliente.
var MinVersion = Version{Major: 0, Minor: 48, Patch: 0}

// String returns the canonical Major.Minor.Patch version string.
func (v Version) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// AtLeast reports whether v is greater than or equal to min in Major.Minor.Patch order.
func (v Version) AtLeast(min Version) bool {
	if v.Major != min.Major {
		return v.Major > min.Major
	}
	if v.Minor != min.Minor {
		return v.Minor > min.Minor
	}
	return v.Patch >= min.Patch
}

// ParseVersion parses the output of `jj --version` (e.g. "jj 0.48.0-7c41378fab").
func ParseVersion(output string) (Version, error) {
	raw := strings.TrimSpace(output)
	if raw == "" {
		return Version{}, errors.New("empty version output")
	}

	fields := strings.Fields(raw)
	if len(fields) != 2 || fields[0] != "jj" {
		return Version{}, fmt.Errorf("unexpected jj version output: %q", raw)
	}

	verStr := fields[1]
	core := verStr
	if idx := strings.IndexAny(verStr, "-+"); idx >= 0 {
		if idx == len(verStr)-1 {
			return Version{}, fmt.Errorf("malformed jj version suffix in %q", raw)
		}
		core = verStr[:idx]
	}

	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return Version{}, fmt.Errorf("expected Major.Minor.Patch in %q", raw)
	}

	major, err := parseUintComponent(parts[0])
	if err != nil {
		return Version{}, fmt.Errorf("invalid major version in %q: %w", raw, err)
	}
	minor, err := parseUintComponent(parts[1])
	if err != nil {
		return Version{}, fmt.Errorf("invalid minor version in %q: %w", raw, err)
	}
	patch, err := parseUintComponent(parts[2])
	if err != nil {
		return Version{}, fmt.Errorf("invalid patch version in %q: %w", raw, err)
	}

	return Version{
		Major: major,
		Minor: minor,
		Patch: patch,
		Raw:   raw,
	}, nil
}

func parseUintComponent(s string) (int, error) {
	if s == "" {
		return 0, errors.New("empty component")
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, fmt.Errorf("non-digit character in %q", s)
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, err
	}
	return n, nil
}

// CheckBinaryVersion executes `<bin> --version`, parses the version, and
// verifies that it meets MinVersion (jj >= 0.48.0).
func CheckBinaryVersion(ctx context.Context, bin string) (Version, error) {
	if strings.TrimSpace(bin) == "" {
		return Version{}, errors.New("jj binary path is empty")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	cmd := exec.CommandContext(ctx, bin, "--version")
	hideWindowCmd(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = strings.TrimSpace(stdout.String())
		}
		if errMsg != "" {
			return Version{}, fmt.Errorf("run %s --version: %w: %s", bin, err, errMsg)
		}
		return Version{}, fmt.Errorf("run %s --version: %w", bin, err)
	}

	v, err := ParseVersion(stdout.String())
	if err != nil {
		return Version{}, fmt.Errorf("parse %s --version: %w", bin, err)
	}
	if !v.AtLeast(MinVersion) {
		return Version{}, fmt.Errorf("jj version %s (%s) is below minimum required %s", v, v.Raw, MinVersion)
	}
	return v, nil
}
