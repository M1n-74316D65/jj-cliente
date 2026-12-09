package repo

import (
	"os"
	"path"
	"path/filepath"
	"strings"
)

const maxIgnoreFileBytes = 256 << 10

type ignoreRule struct {
	baseDir string // slash-separated relative dir containing the ignore file, "" at repo root
	pattern string
	dirOnly bool
	negated bool
	hasSep  bool
}

// IgnoreMatcher prunes VCS internal directories, common vendor/build outputs,
// and nested .gitignore / .jjignore patterns when configuring FileWatchOptions.Ignore.
type IgnoreMatcher struct {
	rules []ignoreRule
}

var defaultIgnoredDirNames = map[string]bool{
	".jj":          true,
	".git":         true,
	"node_modules": true,
	"target":       true,
	"build":        true,
	"dist":         true,
	".next":        true,
	".nuxt":        true,
	".cache":       true,
	"vendor":       true,
	".venv":        true,
	"__pycache__":  true,
}

// LoadIgnoreMatcher scans wsRoot for .gitignore and .jjignore files without
// descending into always-ignored directories (such as .git, .jj, or node_modules).
func LoadIgnoreMatcher(wsRoot string) *IgnoreMatcher {
	m := &IgnoreMatcher{}
	if strings.TrimSpace(wsRoot) == "" {
		return m
	}
	if resolved, err := filepath.EvalSymlinks(wsRoot); err == nil && resolved != "" {
		wsRoot = resolved
	}

	var walk func(absDir, relDir string, depth int)
	walk = func(absDir, relDir string, depth int) {
		if depth > 12 {
			return
		}
		entries, err := os.ReadDir(absDir)
		if err != nil {
			return
		}
		// Read .gitignore first, then .jjignore (jj-specific ignore takes later precedence).
		for _, fname := range []string{".gitignore", ".jjignore"} {
			if data, readErr := readLimitedFile(filepath.Join(absDir, fname), maxIgnoreFileBytes); readErr == nil {
				m.addRulesFromFile(relDir, string(data))
			}
		}
		for _, ent := range entries {
			if !ent.IsDir() || ent.Type()&os.ModeSymlink != 0 {
				continue
			}
			name := ent.Name()
			if defaultIgnoredDirNames[name] {
				continue
			}
			childRel := name
			if relDir != "" {
				childRel = relDir + "/" + name
			}
			if m.ShouldIgnore(childRel, true) {
				continue
			}
			walk(filepath.Join(absDir, name), childRel, depth+1)
		}
	}

	walk(wsRoot, "", 0)
	return m
}

func readLimitedFile(p string, maxBytes int64) ([]byte, error) {
	info, err := os.Lstat(p)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxBytes {
		if err == nil {
			err = os.ErrInvalid
		}
		return nil, err
	}
	return os.ReadFile(p)
}

func (m *IgnoreMatcher) addRulesFromFile(baseDir, content string) {
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var negated bool
		if strings.HasPrefix(line, "!") {
			negated = true
			line = strings.TrimPrefix(line, "!")
		}
		line = strings.TrimPrefix(line, "/")
		var dirOnly bool
		if strings.HasSuffix(line, "/") {
			dirOnly = true
			line = strings.TrimSuffix(line, "/")
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		m.rules = append(m.rules, ignoreRule{
			baseDir: baseDir,
			pattern: line,
			dirOnly: dirOnly,
			negated: negated,
			hasSep:  strings.Contains(line, "/"),
		})
	}
}

// ShouldIgnore reports whether relPath (slash-separated relative to workspace
// root) should be ignored by workspace file watching.
func (m *IgnoreMatcher) ShouldIgnore(relPath string, isDir bool) bool {
	if relPath == "" || relPath == "." {
		return false
	}
	slashed := strings.ReplaceAll(relPath, "\\", "/")
	norm := path.Clean(slashed)
	norm = strings.TrimLeft(norm, "/")
	norm = strings.TrimPrefix(norm, "./")
	if norm == "." || norm == "" || norm == ".." || strings.HasPrefix(norm, "../") {
		return false
	}

	for _, seg := range strings.Split(norm, "/") {
		if defaultIgnoredDirNames[seg] {
			return true
		}
	}
	if m == nil || len(m.rules) == 0 {
		return false
	}

	// If any ancestor directory is ignored, descendants are also ignored.
	parts := strings.Split(norm, "/")
	for i := 1; i < len(parts); i++ {
		anc := strings.Join(parts[:i], "/")
		if m.matchRules(anc, true) {
			return true
		}
	}
	return m.matchRules(norm, isDir)
}

func (m *IgnoreMatcher) matchRules(norm string, isDir bool) bool {
	ignored := false
	for _, r := range m.rules {
		if matchIgnoreRule(r, norm, isDir) {
			ignored = !r.negated
		}
	}
	return ignored
}

func matchIgnoreRule(r ignoreRule, norm string, isDir bool) bool {
	if r.dirOnly && !isDir {
		return false
	}

	rel := norm
	if r.baseDir != "" {
		prefix := r.baseDir + "/"
		if !strings.HasPrefix(norm, prefix) {
			return false
		}
		rel = strings.TrimPrefix(norm, prefix)
	}

	pat := r.pattern
	if !r.hasSep {
		base := path.Base(rel)
		if ok, _ := path.Match(pat, base); ok {
			return true
		}
		// If a parent segment matches as a dir pattern, also ignore descendants.
		for _, seg := range strings.Split(rel, "/") {
			if ok, _ := path.Match(pat, seg); ok {
				return true
			}
		}
		return false
	}

	pat = strings.TrimPrefix(pat, "**/")
	if ok, _ := path.Match(pat, rel); ok {
		return true
	}
	return strings.HasPrefix(rel, strings.TrimSuffix(pat, "/**")+"/")
}
