package jj

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// UnsafeSetting describes a repository- or workspace-scoped configuration
// setting that may execute external commands or alter security boundaries.
type UnsafeSetting struct {
	Source string
	Key    string
	Value  string
}

// TrustReport holds the canonical workspace root and any unsafe configuration
// overrides discovered before invoking jj.
type TrustReport struct {
	CanonicalRoot string
	Findings      []UnsafeSetting
}

// RequiresPrompt reports whether any unsafe configuration overrides were found.
func (r TrustReport) RequiresPrompt() bool {
	return len(r.Findings) > 0
}

// TrustFingerprint returns a deterministic SHA-256 hex digest over r's
// canonical root and sorted findings, or "" when r requires no prompt.
func TrustFingerprint(r TrustReport) string {
	if !r.RequiresPrompt() {
		return ""
	}
	sorted := make([]UnsafeSetting, len(r.Findings))
	copy(sorted, r.Findings)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Source != sorted[j].Source {
			return sorted[i].Source < sorted[j].Source
		}
		if sorted[i].Key != sorted[j].Key {
			return sorted[i].Key < sorted[j].Key
		}
		return sorted[i].Value < sorted[j].Value
	})

	h := sha256.New()
	_, _ = h.Write([]byte(canonicalOrClean(r.CanonicalRoot)))
	_, _ = h.Write([]byte{'\n'})
	for _, f := range sorted {
		_, _ = h.Write([]byte(f.Source))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(f.Key))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(f.Value))
		_, _ = h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// DefaultUserConfigRoot returns Jujutsu's default user config directory derived
// purely from env and standard OS paths without spawning any jj subprocess.
func DefaultUserConfigRoot(env []string) string {
	lookup := func(name string) string {
		var val string
		for _, kv := range env {
			k, v, ok := strings.Cut(kv, "=")
			if !ok {
				continue
			}
			if runtime.GOOS == "windows" {
				if strings.EqualFold(k, name) {
					val = v
				}
			} else if k == name {
				val = v
			}
		}
		return strings.TrimSpace(val)
	}

	if runtime.GOOS == "windows" {
		if appData := lookup("APPDATA"); appData != "" {
			return canonicalOrClean(filepath.Join(appData, "jj"))
		}
		if dir, err := os.UserConfigDir(); err == nil && strings.TrimSpace(dir) != "" {
			return canonicalOrClean(filepath.Join(dir, "jj"))
		}
		return ""
	}

	if xdg := lookup("XDG_CONFIG_HOME"); xdg != "" {
		return canonicalOrClean(filepath.Join(xdg, "jj"))
	}
	if home := lookup("HOME"); home != "" {
		return canonicalOrClean(filepath.Join(home, ".config", "jj"))
	}
	if dir, err := os.UserConfigDir(); err == nil && strings.TrimSpace(dir) != "" {
		return canonicalOrClean(filepath.Join(dir, "jj"))
	}
	return ""
}

// ScanRepoTrust scans repository-local Jujutsu and Git config files as well as
// matching pre-existing per-repo/per-workspace configs under userConfigRoot for
// unsafe override keys without invoking external tools.
func ScanRepoTrust(ws WorkspaceLayout, userConfigRoot string) (TrustReport, error) {
	if strings.TrimSpace(ws.WorkspaceRoot) == "" && strings.TrimSpace(ws.RepoDir) == "" {
		return TrustReport{}, errors.New("workspace layout has empty WorkspaceRoot and RepoDir")
	}

	var canonRoot string
	if strings.TrimSpace(ws.WorkspaceRoot) != "" {
		canonRoot = canonicalOrClean(ws.WorkspaceRoot)
	} else {
		canonRepo := canonicalOrClean(ws.RepoDir)
		canonRoot = filepath.Dir(filepath.Dir(canonRepo))
	}

	var jjDir string
	if strings.TrimSpace(ws.WorkspaceRoot) != "" {
		jjDir = canonicalOrClean(filepath.Join(canonRoot, ".jj"))
	}

	repoDir := canonicalOrClean(ws.RepoDir)
	if repoDir == "" && jjDir != "" {
		if _, err := os.Stat(filepath.Join(jjDir, "repo")); err == nil {
			resolved, _, err := resolveJJRepoPath(jjDir)
			if err != nil {
				return TrustReport{}, err
			}
			repoDir = resolved
		} else if !errors.Is(err, os.ErrNotExist) {
			return TrustReport{}, fmt.Errorf("stat %s: %w", filepath.Join(jjDir, "repo"), err)
		}
	}

	gitDir := canonicalOrClean(ws.GitDir)
	if gitDir == "" && strings.TrimSpace(ws.WorkspaceRoot) != "" {
		_, resolvedGit, err := resolveColocatedGit(canonRoot)
		if err != nil {
			return TrustReport{}, err
		}
		gitDir = resolvedGit
	}

	report := TrustReport{
		CanonicalRoot: canonRoot,
	}
	seen := make(map[string]bool)

	scanTOMLIfExists := func(path, source string) error {
		key := dedupePathKey(path)
		if seen[key] {
			return nil
		}
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		seen[key] = true
		findings, err := scanJJTOML(source, string(data))
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		report.Findings = append(report.Findings, findings...)
		return nil
	}

	scanGitINI := func(path, source string) error {
		key := dedupePathKey(path)
		if seen[key] {
			return nil
		}
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		seen[key] = true
		findings, err := scanGitConfigINI(source, string(data))
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		report.Findings = append(report.Findings, findings...)
		return nil
	}

	if repoDir != "" {
		if err := scanTOMLIfExists(filepath.Join(repoDir, "config.toml"), ".jj/repo/config.toml"); err != nil {
			return TrustReport{}, err
		}
	}
	if jjDir != "" {
		if err := scanTOMLIfExists(filepath.Join(jjDir, "workspace-config.toml"), ".jj/workspace-config.toml"); err != nil {
			return TrustReport{}, err
		}
		if err := scanTOMLIfExists(filepath.Join(jjDir, "config.toml"), ".jj/config.toml"); err != nil {
			return TrustReport{}, err
		}
	}

	if gitDir != "" {
		if err := scanGitINI(filepath.Join(gitDir, "config"), ".git/config"); err != nil {
			return TrustReport{}, err
		}
		if err := scanGitINI(filepath.Join(gitDir, "config.worktree"), ".git/config.worktree"); err != nil {
			return TrustReport{}, err
		}
		commonDirPath := filepath.Join(gitDir, "commondir")
		if data, err := os.ReadFile(commonDirPath); err == nil {
			rel := strings.TrimSpace(string(data))
			if rel != "" {
				commonDir := filepath.FromSlash(rel)
				if !filepath.IsAbs(commonDir) {
					commonDir = filepath.Join(gitDir, commonDir)
				}
				commonDir = canonicalOrClean(commonDir)
				if err := scanGitINI(filepath.Join(commonDir, "config"), ".git/config"); err != nil {
					return TrustReport{}, err
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return TrustReport{}, fmt.Errorf("read %s: %w", commonDirPath, err)
		}
	}

	if repoDir != "" {
		storeDir := filepath.Join(repoDir, "store")
		gitTargetFile := filepath.Join(storeDir, "git_target")
		if data, err := os.ReadFile(gitTargetFile); err == nil {
			rel := strings.TrimSpace(string(data))
			if rel != "" {
				target := filepath.FromSlash(rel)
				if !filepath.IsAbs(target) {
					target = filepath.Join(storeDir, target)
				}
				target = canonicalOrClean(target)
				source := ".jj/repo/store/git/config"
				if gitDir != "" && samePath(target, gitDir) {
					source = ".git/config"
				}
				if err := scanGitINI(filepath.Join(target, "config"), source); err != nil {
					return TrustReport{}, err
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return TrustReport{}, fmt.Errorf("read %s: %w", gitTargetFile, err)
		}
		if err := scanGitINI(filepath.Join(storeDir, "git", "config"), ".jj/repo/store/git/config"); err != nil {
			return TrustReport{}, err
		}
	}

	if strings.TrimSpace(userConfigRoot) != "" {
		cfgRoot := canonicalOrClean(userConfigRoot)
		if repoDir != "" {
			if err := scanUserScopedConfigs(cfgRoot, "repos", filepath.Join(repoDir, "config-id"), ".jj/repo/config-id", repoDir, &report, scanTOMLIfExists); err != nil {
				return TrustReport{}, err
			}
		}
		if jjDir != "" {
			if err := scanUserScopedConfigs(cfgRoot, "workspaces", filepath.Join(jjDir, "workspace-config-id"), ".jj/workspace-config-id", jjDir, &report, scanTOMLIfExists); err != nil {
				return TrustReport{}, err
			}
		}
	}

	return report, nil
}

func scanUserScopedConfigs(
	cfgRoot, subdir, idFile, idSource, expectedTarget string,
	report *TrustReport,
	scanTOML func(path, source string) error,
) error {
	if data, err := os.ReadFile(idFile); err == nil {
		id := strings.TrimSpace(string(data))
		if id != "" {
			if !isSafeConfigID(id) {
				report.Findings = append(report.Findings, UnsafeSetting{
					Source: idSource,
					Key:    "config-id",
					Value:  id,
				})
			} else {
				cfgPath := filepath.Join(cfgRoot, subdir, id, "config.toml")
				if err := scanTOML(cfgPath, cfgPath); err != nil {
					return err
				}
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read %s: %w", idFile, err)
	}

	parent := filepath.Join(cfgRoot, subdir)
	entries, err := os.ReadDir(parent)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", parent, err)
	}
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		dirPath := filepath.Join(parent, ent.Name())
		metaData, err := os.ReadFile(filepath.Join(dirPath, "metadata.binpb"))
		if err != nil {
			continue
		}
		metaTarget, ok := decodeMetadataBinpb(metaData)
		if !ok || strings.TrimSpace(metaTarget) == "" {
			continue
		}
		if samePath(canonicalOrClean(metaTarget), expectedTarget) {
			cfgPath := filepath.Join(dirPath, "config.toml")
			if err := scanTOML(cfgPath, cfgPath); err != nil {
				return err
			}
		}
	}
	return nil
}

func isSafeConfigID(id string) bool {
	if id == "" || id == "." || id == ".." {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}

func decodeMetadataBinpb(data []byte) (string, bool) {
	i := 0
	for i < len(data) {
		tag, n := binary.Uvarint(data[i:])
		if n <= 0 {
			return "", false
		}
		i += n
		fieldNum := tag >> 3
		wireType := tag & 0x7
		switch wireType {
		case 0:
			_, vn := binary.Uvarint(data[i:])
			if vn <= 0 {
				return "", false
			}
			i += vn
		case 1:
			if i+8 > len(data) {
				return "", false
			}
			i += 8
		case 2:
			l, ln := binary.Uvarint(data[i:])
			if ln <= 0 || l > uint64(len(data)-i-ln) {
				return "", false
			}
			i += ln
			end := i + int(l)
			if fieldNum == 1 {
				return string(data[i:end]), true
			}
			i = end
		case 5:
			if i+4 > len(data) {
				return "", false
			}
			i += 4
		default:
			return "", false
		}
	}
	return "", false
}

func canonicalOrClean(p string) string {
	if strings.TrimSpace(p) == "" {
		return ""
	}
	p = stripWindowsVerbatimPrefix(p)
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	if eval, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(stripWindowsVerbatimPrefix(eval))
	}
	return filepath.Clean(stripWindowsVerbatimPrefix(abs))
}

func stripWindowsVerbatimPrefix(p string) string {
	if runtime.GOOS != "windows" {
		return p
	}
	if strings.HasPrefix(p, `\\?\UNC\`) {
		return `\\` + strings.TrimPrefix(p, `\\?\UNC\`)
	}
	if len(p) >= 6 && strings.HasPrefix(p, `\\?\`) && p[5] == ':' {
		return p[4:]
	}
	return p
}

func dedupePathKey(p string) string {
	c := canonicalOrClean(p)
	if runtime.GOOS == "windows" {
		return strings.ToLower(c)
	}
	return c
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// --- TOML scanner for jj config.toml ---

type tomlKV struct {
	key    []string
	val    string
	quoted bool
}

type tomlParser struct {
	src string
	pos int
}

func scanJJTOML(source, content string) ([]UnsafeSetting, error) {
	content = strings.TrimPrefix(content, "\xef\xbb\xbf")
	p := &tomlParser{src: content}
	var tablePrefix []string
	var findings []UnsafeSetting

	emitKV := func(segs []string, val string) {
		norm := normalizeJJKeySegments(segs)
		if isUnsafeJJKey(norm) {
			findings = append(findings, UnsafeSetting{
				Source: source,
				Key:    formatTOMLKey(norm),
				Value:  val,
			})
		}
	}

	for {
		p.skipWSAndComments()
		if p.eof() {
			break
		}
		if p.src[p.pos] == '[' {
			isArray := false
			p.pos++
			if !p.eof() && p.src[p.pos] == '[' {
				isArray = true
				p.pos++
			}
			p.skipInlineWS()
			segs, err := p.parseDottedKey()
			if err != nil {
				return nil, err
			}
			p.skipInlineWS()
			if isArray {
				if p.pos+1 >= len(p.src) || p.src[p.pos] != ']' || p.src[p.pos+1] != ']' {
					return nil, fmt.Errorf("expected ']]' closing table array header at byte %d", p.pos)
				}
				p.pos += 2
			} else {
				if p.eof() || p.src[p.pos] != ']' {
					return nil, fmt.Errorf("expected ']' closing table header at byte %d", p.pos)
				}
				p.pos++
			}
			p.skipInlineWSAndComment()
			if !p.eof() && p.src[p.pos] != '\n' && p.src[p.pos] != '\r' {
				return nil, fmt.Errorf("unexpected trailing token after table header at byte %d", p.pos)
			}
			tablePrefix = segs
			continue
		}

		keySegs, err := p.parseDottedKey()
		if err != nil {
			return nil, err
		}
		p.skipInlineWS()
		if p.eof() || p.src[p.pos] != '=' {
			return nil, fmt.Errorf("expected '=' after key at byte %d", p.pos)
		}
		p.pos++
		p.skipInlineWS()

		fullPrefix := append(append([]string(nil), tablePrefix...), keySegs...)
		kvs, err := p.parseValue(fullPrefix)
		if err != nil {
			return nil, err
		}
		for _, kv := range kvs {
			emitKV(kv.key, kv.val)
		}
		p.skipInlineWSAndComment()
		if !p.eof() && p.src[p.pos] != '\n' && p.src[p.pos] != '\r' {
			return nil, fmt.Errorf("unexpected trailing token after value at byte %d", p.pos)
		}
	}

	return findings, nil
}

func normalizeJJKeySegments(segs []string) []string {
	for len(segs) > 0 && segs[0] == "--scope" {
		segs = segs[1:]
	}
	return segs
}

func isUnsafeJJKey(segs []string) bool {
	if len(segs) == 0 {
		return false
	}
	switch segs[0] {
	case "fsmonitor":
		return true
	case "ui":
		if len(segs) < 2 {
			return false
		}
		switch segs[1] {
		case "diff-formatter", "pager", "editor", "diff-editor", "merge-editor":
			return true
		}
	case "git":
		return len(segs) >= 2 && segs[1] == "executable-path"
	case "merge-tools", "signing":
		return true
	case "fix":
		return len(segs) >= 2 && segs[1] == "tools"
	}
	return false
}

func isBareTOMLKey(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return true
}

func formatTOMLKey(segs []string) string {
	parts := make([]string, len(segs))
	for i, seg := range segs {
		if isBareTOMLKey(seg) {
			parts[i] = seg
		} else {
			parts[i] = FormatTOMLString(seg)
		}
	}
	return strings.Join(parts, ".")
}

func (p *tomlParser) eof() bool {
	return p.pos >= len(p.src)
}

func (p *tomlParser) skipInlineWS() {
	for !p.eof() && (p.src[p.pos] == ' ' || p.src[p.pos] == '\t') {
		p.pos++
	}
}

func (p *tomlParser) skipInlineWSAndComment() {
	p.skipInlineWS()
	if !p.eof() && p.src[p.pos] == '#' {
		for !p.eof() && p.src[p.pos] != '\n' {
			p.pos++
		}
	}
}

func (p *tomlParser) skipWSAndComments() {
	for !p.eof() {
		switch p.src[p.pos] {
		case ' ', '\t', '\r', '\n':
			p.pos++
		case '#':
			for !p.eof() && p.src[p.pos] != '\n' {
				p.pos++
			}
		default:
			return
		}
	}
}

func (p *tomlParser) parseDottedKey() ([]string, error) {
	var segs []string
	for {
		p.skipInlineWS()
		seg, err := p.parseKeySegment()
		if err != nil {
			return nil, err
		}
		segs = append(segs, seg)
		p.skipInlineWS()
		if !p.eof() && p.src[p.pos] == '.' {
			p.pos++
			continue
		}
		break
	}
	return segs, nil
}

func (p *tomlParser) parseKeySegment() (string, error) {
	if p.eof() {
		return "", fmt.Errorf("unexpected EOF expecting key at byte %d", p.pos)
	}
	switch p.src[p.pos] {
	case '"':
		return p.parseBasicString()
	case '\'':
		return p.parseLiteralString()
	default:
		start := p.pos
		for !p.eof() {
			c := p.src[p.pos]
			if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
				p.pos++
				continue
			}
			break
		}
		if p.pos == start {
			return "", fmt.Errorf("invalid key character %q at byte %d", p.src[p.pos], p.pos)
		}
		return p.src[start:p.pos], nil
	}
}

func (p *tomlParser) parseValue(prefix []string) ([]tomlKV, error) {
	if p.eof() {
		return nil, fmt.Errorf("unexpected EOF expecting value at byte %d", p.pos)
	}
	switch p.src[p.pos] {
	case '"':
		if strings.HasPrefix(p.src[p.pos:], `"""`) {
			s, err := p.parseMultilineBasicString()
			if err != nil {
				return nil, err
			}
			return []tomlKV{{key: prefix, val: s, quoted: true}}, nil
		}
		s, err := p.parseBasicString()
		if err != nil {
			return nil, err
		}
		return []tomlKV{{key: prefix, val: s, quoted: true}}, nil
	case '\'':
		if strings.HasPrefix(p.src[p.pos:], `'''`) {
			s, err := p.parseMultilineLiteralString()
			if err != nil {
				return nil, err
			}
			return []tomlKV{{key: prefix, val: s, quoted: true}}, nil
		}
		s, err := p.parseLiteralString()
		if err != nil {
			return nil, err
		}
		return []tomlKV{{key: prefix, val: s, quoted: true}}, nil
	case '[':
		repr, nested, err := p.parseArrayValue(prefix)
		if err != nil {
			return nil, err
		}
		out := make([]tomlKV, 0, 1+len(nested))
		out = append(out, tomlKV{key: prefix, val: repr})
		out = append(out, nested...)
		return out, nil
	case '{':
		return p.parseInlineTable(prefix)
	default:
		start := p.pos
		for !p.eof() {
			c := p.src[p.pos]
			if c == '\n' || c == '\r' || c == '#' || c == ',' || c == ']' || c == '}' {
				break
			}
			p.pos++
		}
		val := strings.TrimSpace(p.src[start:p.pos])
		if val == "" {
			return nil, fmt.Errorf("empty value at byte %d", start)
		}
		return []tomlKV{{key: prefix, val: val}}, nil
	}
}

func (p *tomlParser) parseInlineTable(prefix []string) ([]tomlKV, error) {
	p.pos++ // consume '{'
	var out []tomlKV
	for {
		p.skipWSAndComments()
		if p.eof() {
			return nil, fmt.Errorf("unterminated inline table at byte %d", p.pos)
		}
		if p.src[p.pos] == '}' {
			p.pos++
			if len(out) == 0 {
				return []tomlKV{{key: prefix, val: "{}"}}, nil
			}
			return out, nil
		}
		keySegs, err := p.parseDottedKey()
		if err != nil {
			return nil, err
		}
		p.skipWSAndComments()
		if p.eof() || p.src[p.pos] != '=' {
			return nil, fmt.Errorf("expected '=' inside inline table at byte %d", p.pos)
		}
		p.pos++
		p.skipWSAndComments()
		subPrefix := append(append([]string(nil), prefix...), keySegs...)
		kvs, err := p.parseValue(subPrefix)
		if err != nil {
			return nil, err
		}
		out = append(out, kvs...)
		p.skipWSAndComments()
		if p.eof() {
			return nil, fmt.Errorf("unterminated inline table at byte %d", p.pos)
		}
		if p.src[p.pos] == ',' {
			p.pos++
			continue
		}
		if p.src[p.pos] == '}' {
			continue
		}
		return nil, fmt.Errorf("expected ',' or '}' in inline table at byte %d", p.pos)
	}
}

func (p *tomlParser) parseArrayValue(prefix []string) (string, []tomlKV, error) {
	p.pos++ // consume '['
	var items []string
	var nested []tomlKV
	for {
		p.skipWSAndComments()
		if p.eof() {
			return "", nil, fmt.Errorf("unterminated array at byte %d", p.pos)
		}
		if p.src[p.pos] == ']' {
			p.pos++
			return "[" + strings.Join(items, ", ") + "]", nested, nil
		}
		switch p.src[p.pos] {
		case '[':
			subRepr, subNested, err := p.parseArrayValue(prefix)
			if err != nil {
				return "", nil, err
			}
			items = append(items, subRepr)
			nested = append(nested, subNested...)
		case '{':
			elemKVs, err := p.parseInlineTable(nil)
			if err != nil {
				return "", nil, err
			}
			items = append(items, formatInlineKVs(elemKVs))
			for _, kv := range elemKVs {
				if len(kv.key) == 0 {
					continue
				}
				fullKey := make([]string, 0, len(prefix)+len(kv.key))
				fullKey = append(fullKey, prefix...)
				fullKey = append(fullKey, kv.key...)
				nested = append(nested, tomlKV{key: fullKey, val: kv.val, quoted: kv.quoted})
			}
		default:
			kvs, err := p.parseValue(nil)
			if err != nil {
				return "", nil, err
			}
			if len(kvs) == 1 && len(kvs[0].key) == 0 {
				items = append(items, formatTOMLArrayItem(kvs[0].val, kvs[0].quoted))
			}
		}
		p.skipWSAndComments()
		if p.eof() {
			return "", nil, fmt.Errorf("unterminated array at byte %d", p.pos)
		}
		if p.src[p.pos] == ',' {
			p.pos++
			continue
		}
		if p.src[p.pos] == ']' {
			continue
		}
		return "", nil, fmt.Errorf("expected ',' or ']' in array at byte %d", p.pos)
	}
}

func formatInlineKVs(kvs []tomlKV) string {
	if len(kvs) == 0 {
		return "{}"
	}
	parts := make([]string, 0, len(kvs))
	for _, kv := range kvs {
		if len(kv.key) == 0 {
			continue
		}
		parts = append(parts, formatTOMLKey(kv.key)+" = "+formatTOMLArrayItem(kv.val, kv.quoted))
	}
	return "{ " + strings.Join(parts, ", ") + " }"
}

func formatTOMLArrayItem(s string, quoted bool) string {
	if quoted {
		return FormatTOMLString(s)
	}
	if s == "" {
		return `""`
	}
	if strings.HasPrefix(s, "[") || strings.HasPrefix(s, "{") || s == "true" || s == "false" {
		return s
	}
	if _, err := strconv.ParseInt(s, 0, 64); err == nil {
		return s
	}
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return s
	}
	return FormatTOMLString(s)
}

func (p *tomlParser) parseBasicString() (string, error) {
	p.pos++ // consume '"'
	var b strings.Builder
	for !p.eof() {
		c := p.src[p.pos]
		if c == '"' {
			p.pos++
			return b.String(), nil
		}
		if c == '\n' || c == '\r' {
			return "", fmt.Errorf("newline inside single-line basic string at byte %d", p.pos)
		}
		if c == '\\' {
			r, adv, ok, err := parseTOMLEscape(p.src[p.pos+1:], false)
			if err != nil {
				return "", fmt.Errorf("invalid escape at byte %d: %w", p.pos, err)
			}
			p.pos += 1 + adv
			if ok {
				b.WriteRune(r)
			}
			continue
		}
		r, w := utf8.DecodeRuneInString(p.src[p.pos:])
		b.WriteRune(r)
		p.pos += w
	}
	return "", fmt.Errorf("unterminated basic string at byte %d", p.pos)
}

func (p *tomlParser) parseMultilineBasicString() (string, error) {
	p.pos += 3 // consume '"""'
	if strings.HasPrefix(p.src[p.pos:], "\r\n") {
		p.pos += 2
	} else if !p.eof() && p.src[p.pos] == '\n' {
		p.pos++
	}
	var b strings.Builder
	for !p.eof() {
		if strings.HasPrefix(p.src[p.pos:], `"""`) {
			quotes := 0
			for !p.eof() && p.src[p.pos] == '"' && quotes < 5 {
				quotes++
				p.pos++
			}
			for i := 0; i < quotes-3; i++ {
				b.WriteByte('"')
			}
			return b.String(), nil
		}
		if p.src[p.pos] == '\\' {
			r, adv, ok, err := parseTOMLEscape(p.src[p.pos+1:], true)
			if err != nil {
				return "", fmt.Errorf("invalid multiline escape at byte %d: %w", p.pos, err)
			}
			p.pos += 1 + adv
			if ok {
				b.WriteRune(r)
			}
			continue
		}
		r, w := utf8.DecodeRuneInString(p.src[p.pos:])
		b.WriteRune(r)
		p.pos += w
	}
	return "", fmt.Errorf("unterminated multiline basic string at byte %d", p.pos)
}

func (p *tomlParser) parseLiteralString() (string, error) {
	p.pos++ // consume '\''
	start := p.pos
	for !p.eof() {
		c := p.src[p.pos]
		if c == '\'' {
			s := p.src[start:p.pos]
			p.pos++
			return s, nil
		}
		if c == '\n' || c == '\r' {
			return "", fmt.Errorf("newline inside single-line literal string at byte %d", p.pos)
		}
		p.pos++
	}
	return "", fmt.Errorf("unterminated literal string at byte %d", p.pos)
}

func (p *tomlParser) parseMultilineLiteralString() (string, error) {
	p.pos += 3 // consume "'''"
	if strings.HasPrefix(p.src[p.pos:], "\r\n") {
		p.pos += 2
	} else if !p.eof() && p.src[p.pos] == '\n' {
		p.pos++
	}
	start := p.pos
	for !p.eof() {
		if strings.HasPrefix(p.src[p.pos:], `'''`) {
			end := p.pos
			quotes := 0
			for !p.eof() && p.src[p.pos] == '\'' && quotes < 5 {
				quotes++
				p.pos++
			}
			return p.src[start:end] + strings.Repeat("'", quotes-3), nil
		}
		p.pos++
	}
	return "", fmt.Errorf("unterminated multiline literal string at byte %d", p.pos)
}

func parseTOMLEscape(rest string, multiline bool) (rune, int, bool, error) {
	if len(rest) == 0 {
		return 0, 0, false, errors.New("trailing backslash")
	}
	switch rest[0] {
	case '"':
		return '"', 1, true, nil
	case '\\':
		return '\\', 1, true, nil
	case 'b':
		return '\b', 1, true, nil
	case 'e':
		return 0x1b, 1, true, nil
	case 'f':
		return '\f', 1, true, nil
	case 'n':
		return '\n', 1, true, nil
	case 'r':
		return '\r', 1, true, nil
	case 't':
		return '\t', 1, true, nil
	case 'x':
		if len(rest) < 3 {
			return 0, 0, false, errors.New("short \\x escape")
		}
		v, err := strconv.ParseUint(rest[1:3], 16, 32)
		if err != nil {
			return 0, 0, false, err
		}
		return rune(v), 3, true, nil
	case 'u':
		if len(rest) < 5 {
			return 0, 0, false, errors.New("short \\u escape")
		}
		v, err := strconv.ParseUint(rest[1:5], 16, 32)
		if err != nil {
			return 0, 0, false, err
		}
		return rune(v), 5, true, nil
	case 'U':
		if len(rest) < 9 {
			return 0, 0, false, errors.New("short \\U escape")
		}
		v, err := strconv.ParseUint(rest[1:9], 16, 32)
		if err != nil {
			return 0, 0, false, err
		}
		return rune(v), 9, true, nil
	case ' ', '\t', '\r', '\n':
		if !multiline {
			return 0, 0, false, fmt.Errorf("unknown escape \\%c", rest[0])
		}
		// Line-ending backslash trims whitespace and newlines if there is a newline before non-ws.
		i := 0
		sawNewline := false
		for i < len(rest) {
			switch rest[i] {
			case ' ', '\t':
				i++
			case '\r', '\n':
				sawNewline = true
				i++
			default:
				if !sawNewline {
					return 0, 0, false, errors.New("whitespace escape without newline in multiline string")
				}
				return 0, i, false, nil
			}
		}
		if !sawNewline {
			return 0, 0, false, errors.New("whitespace escape without newline in multiline string")
		}
		return 0, i, false, nil
	default:
		return 0, 0, false, fmt.Errorf("unknown escape \\%c", rest[0])
	}
}

// --- INI scanner for .git/config ---

func scanGitConfigINI(source, content string) ([]UnsafeSetting, error) {
	content = strings.TrimPrefix(content, "\xef\xbb\xbf")
	var findings []UnsafeSetting
	var curSection, curSubsection string

	i := 0
	n := len(content)
	for i < n {
		// Skip whitespace and newlines.
		for i < n && (content[i] == ' ' || content[i] == '\t' || content[i] == '\r' || content[i] == '\n') {
			i++
		}
		if i >= n {
			break
		}
		// Skip comments.
		if content[i] == '#' || content[i] == ';' {
			for i < n && content[i] != '\n' {
				i++
			}
			continue
		}
		// Section header: [section] or [section "subsection"] or [section.subsection]
		if content[i] == '[' {
			i++
			for i < n && (content[i] == ' ' || content[i] == '\t') {
				i++
			}
			secStart := i
			for i < n && content[i] != ']' && content[i] != ' ' && content[i] != '\t' && content[i] != '"' && content[i] != '.' && content[i] != '\n' && content[i] != '\r' {
				i++
			}
			secName := content[secStart:i]
			if secName == "" {
				return nil, fmt.Errorf("empty section name in %s at byte %d", source, secStart)
			}
			curSection = strings.ToLower(secName)
			curSubsection = ""

			for i < n && (content[i] == ' ' || content[i] == '\t') {
				i++
			}
			if i < n && content[i] == '.' {
				i++
				subStart := i
				for i < n && content[i] != ']' && content[i] != '\n' && content[i] != '\r' {
					i++
				}
				if i >= n || content[i] != ']' {
					return nil, fmt.Errorf("unterminated section header in %s at byte %d", source, subStart)
				}
				curSubsection = strings.ToLower(strings.TrimSpace(content[subStart:i]))
			} else if i < n && content[i] == '"' {
				i++
				var sub strings.Builder
				closed := false
				for i < n {
					c := content[i]
					if c == '"' {
						i++
						closed = true
						break
					}
					if c == '\n' || c == '\r' {
						return nil, fmt.Errorf("unterminated subsection quote in %s at byte %d", source, i)
					}
					if c == '\\' {
						if i+1 >= n {
							return nil, fmt.Errorf("trailing backslash in subsection quote in %s at byte %d", source, i)
						}
						if content[i+1] == '\n' || content[i+1] == '\r' {
							return nil, fmt.Errorf("unescaped newline in subsection quote in %s at byte %d", source, i)
						}
						i++
					}
					sub.WriteByte(content[i])
					i++
				}
				if !closed {
					return nil, fmt.Errorf("unterminated subsection quote in %s at byte %d", source, i)
				}
				curSubsection = sub.String()
				for i < n && (content[i] == ' ' || content[i] == '\t') {
					i++
				}
			}
			for i < n && (content[i] == ' ' || content[i] == '\t') {
				i++
			}
			if i >= n || content[i] != ']' {
				return nil, fmt.Errorf("unterminated section header in %s at byte %d", source, i)
			}
			i++
			continue
		}

		// Variable line: key [= value]
		keyStart := i
		for i < n && content[i] != '=' && content[i] != ' ' && content[i] != '\t' && content[i] != '\n' && content[i] != '\r' && content[i] != '#' && content[i] != ';' {
			i++
		}
		rawKey := content[keyStart:i]
		if rawKey == "" {
			return nil, fmt.Errorf("empty key name in %s at byte %d", source, keyStart)
		}
		for i < n && (content[i] == ' ' || content[i] == '\t') {
			i++
		}

		val := "true"
		if i < n && content[i] == '=' {
			i++
			for i < n && (content[i] == ' ' || content[i] == '\t') {
				i++
			}
			var vb strings.Builder
			inQuote := false
			for i < n {
				c := content[i]
				if !inQuote && (c == '#' || c == ';') {
					for i < n && content[i] != '\n' {
						i++
					}
					break
				}
				if c == '\r' || c == '\n' {
					if inQuote {
						return nil, fmt.Errorf("unterminated quoted value in %s at byte %d", source, i)
					}
					break
				}
				if c == '\\' {
					if i+1 >= n {
						return nil, fmt.Errorf("trailing backslash at EOF in %s at byte %d", source, i)
					}
					next := content[i+1]
					if next == '\n' {
						i += 2
						continue
					}
					if next == '\r' && i+2 < n && content[i+2] == '\n' {
						i += 3
						continue
					}
					switch next {
					case 'n':
						vb.WriteByte('\n')
					case 't':
						vb.WriteByte('\t')
					case 'b':
						vb.WriteByte('\b')
					case '"', '\\':
						vb.WriteByte(next)
					default:
						vb.WriteByte(next)
					}
					i += 2
					continue
				}
				if c == '"' {
					inQuote = !inQuote
					i++
					continue
				}
				vb.WriteByte(c)
				i++
			}
			if inQuote {
				return nil, fmt.Errorf("unterminated quoted value at EOF in %s", source)
			}
			val = strings.TrimRight(vb.String(), " \t")
		} else {
			if i < n && (content[i] == '#' || content[i] == ';') {
				for i < n && content[i] != '\n' {
					i++
				}
			} else if i < n && content[i] != '\n' && content[i] != '\r' {
				return nil, fmt.Errorf("unexpected token after key %q in %s at byte %d", rawKey, source, i)
			}
		}

		if canonicalKey, unsafe := matchUnsafeGitKey(curSection, curSubsection, rawKey); unsafe {
			findings = append(findings, UnsafeSetting{
				Source: source,
				Key:    canonicalKey,
				Value:  val,
			})
		}
	}
	return findings, nil
}

func matchUnsafeGitKey(section, subsection, rawKey string) (string, bool) {
	if rawKey == "" {
		return "", false
	}
	keyLower := strings.ToLower(rawKey)
	switch section {
	case "core":
		if subsection != "" {
			return "", false
		}
		switch keyLower {
		case "sshcommand":
			return "core.sshCommand", true
		case "fsmonitor":
			return "core.fsmonitor", true
		case "hookspath":
			return "core.hooksPath", true
		case "gitproxy":
			return "core.gitProxy", true
		case "askpass":
			return "core.askPass", true
		case "editor":
			return "core.editor", true
		case "pager":
			return "core.pager", true
		case "alternaterefscommand":
			return "core.alternateRefsCommand", true
		}
	case "credential":
		canonicalVar := ""
		switch keyLower {
		case "helper":
			canonicalVar = "helper"
		case "askpass":
			canonicalVar = "askPass"
		}
		if canonicalVar != "" {
			if subsection == "" {
				return "credential." + canonicalVar, true
			}
			return "credential." + subsection + "." + canonicalVar, true
		}
	case "remote":
		switch keyLower {
		case "uploadpack", "receivepack":
			if subsection == "" {
				return "remote." + keyLower, true
			}
			return "remote." + subsection + "." + keyLower, true
		}
	case "include":
		if subsection == "" {
			return "include." + keyLower, true
		}
		return "include." + subsection + "." + keyLower, true
	case "includeif":
		if subsection == "" {
			return "includeIf." + keyLower, true
		}
		return "includeIf." + subsection + "." + keyLower, true
	case "diff":
		if subsection == "" && keyLower == "external" {
			return "diff.external", true
		}
		if subsection != "" && keyLower == "command" {
			return "diff." + subsection + ".command", true
		}
	case "merge":
		if subsection != "" && keyLower == "driver" {
			return "merge." + subsection + ".driver", true
		}
	case "filter":
		if subsection != "" && (keyLower == "clean" || keyLower == "smudge") {
			return "filter." + subsection + "." + keyLower, true
		}
	case "gpg":
		if keyLower == "program" {
			if subsection == "" {
				return "gpg.program", true
			}
			return "gpg." + subsection + ".program", true
		}
	case "uploadpack":
		if subsection == "" && keyLower == "packobjectshook" {
			return "uploadpack.packObjectsHook", true
		}
	}
	return "", false
}
