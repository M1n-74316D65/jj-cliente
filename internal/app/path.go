package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var standardPATHDirsFunc = standardPATHDirs

// ResolveUserPATH builds a deduplicated PATH string combining baseEnv's PATH,
// a bounded-timeout Unix login-shell PATH probe (on Unix), and standard OS tool
// installation directories (Homebrew, Linuxbrew, Cargo, ~/.local/bin, Nix, and
// Windows Cargo/Scoop/WinGet/Program Files).
func ResolveUserPATH(baseEnv []string) string {
	envPATH, _ := lookupEnv(baseEnv, "PATH")
	envEntries := splitNonEmptyPATH(envPATH)
	discovered := discoverUserPATH(baseEnv)
	standards := standardPATHDirsFunc(baseEnv)

	if shouldPrependDiscovered(envEntries) {
		return mergeUniquePaths(discovered, standards, envEntries)
	}
	return mergeUniquePaths(envEntries, discovered, standards)
}

// FindJJBinary locates an executable jj binary under the given PATH string
// without reading or mutating the process-global PATH environment variable.
func FindJJBinary(userPATH string) (string, error) {
	return findBinary(userPATH, "jj")
}

// FindGitBinary locates an executable git binary under the given PATH string
// without reading or mutating the process-global PATH environment variable.
func FindGitBinary(userPATH string) (string, error) {
	return findBinary(userPATH, "git")
}

func findBinary(userPATH, name string) (string, error) {
	for _, dir := range filepath.SplitList(userPATH) {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		candidate := joinBinaryCandidate(dir, name)
		if found, err := exec.LookPath(candidate); err == nil {
			return found, nil
		}
	}
	return "", fmt.Errorf("%s binary not found in PATH: %w", name, exec.ErrNotFound)
}

func joinBinaryCandidate(dir, name string) string {
	cleaned := filepath.Clean(dir)
	if cleaned == "." {
		// Ensure candidate contains a path separator so exec.LookPath never
		// falls back to searching the process-global PATH.
		return "." + string(filepath.Separator) + name
	}
	joined := filepath.Join(cleaned, name)
	if !strings.ContainsAny(joined, `/\:`) {
		return "." + string(filepath.Separator) + joined
	}
	return joined
}

func splitNonEmptyPATH(pathList string) []string {
	if strings.TrimSpace(pathList) == "" {
		return nil
	}
	raw := filepath.SplitList(pathList)
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		if strings.TrimSpace(entry) == "" {
			continue
		}
		out = append(out, entry)
	}
	return out
}

func mergeUniquePaths(groups ...[]string) string {
	seen := make(map[string]struct{})
	var out []string
	for _, group := range groups {
		for _, raw := range group {
			if strings.TrimSpace(raw) == "" {
				continue
			}
			cleaned := filepath.Clean(raw)
			key := normalizePathKey(cleaned)
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, cleaned)
		}
	}
	return strings.Join(out, string(os.PathListSeparator))
}

func lookupEnv(env []string, key string) (string, bool) {
	var val string
	var found bool
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if envKeyEqual(k, key) {
			val = v
			found = true
		}
	}
	return val, found
}
