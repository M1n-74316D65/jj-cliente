package jj

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ErrNotWorkspace is returned by ResolveWorkspace when no .jj directory exists
// at or above the requested start directory.
var ErrNotWorkspace = errors.New("not a jujutsu workspace")

// WorkspaceLayout describes a resolved Jujutsu workspace on disk, including
// whether it is a secondary workspace (where .jj/repo is a pointer file) and
// whether it is colocated with a Git repository or Git worktree.
//
// All returned paths are cleaned and symlink-resolved (via filepath.EvalSymlinks)
// so relative pointers and cross-OS path comparisons behave consistently.
type WorkspaceLayout struct {
	WorkspaceRoot string
	RepoDir       string
	IsSecondary   bool
	Colocated     bool
	GitDir        string
}

// ResolveWorkspace walks parent directories starting at startDir to locate the
// nearest .jj directory, resolves primary or secondary .jj/repo targets, and
// detects colocated .git directories or gitdir pointer files without spawning jj.
func ResolveWorkspace(startDir string) (WorkspaceLayout, error) {
	if strings.TrimSpace(startDir) == "" {
		return WorkspaceLayout{}, errors.New("workspace start directory is empty")
	}

	absStart, err := filepath.Abs(startDir)
	if err != nil {
		return WorkspaceLayout{}, fmt.Errorf("resolve workspace start path %q: %w", startDir, err)
	}

	startInfo, err := os.Stat(absStart)
	if err != nil {
		return WorkspaceLayout{}, fmt.Errorf("stat workspace start directory %q: %w", absStart, err)
	}
	if !startInfo.IsDir() {
		return WorkspaceLayout{}, fmt.Errorf("workspace start path %q is not a directory", absStart)
	}

	cur, err := canonicalPath(absStart)
	if err != nil {
		return WorkspaceLayout{}, fmt.Errorf("canonicalize workspace start directory %q: %w", absStart, err)
	}

	var wsRoot, jjDir string
	for {
		candidate := filepath.Join(cur, ".jj")
		info, err := os.Stat(candidate)
		if err == nil {
			if !info.IsDir() {
				return WorkspaceLayout{}, fmt.Errorf("invalid jujutsu metadata path %s: not a directory", candidate)
			}
			wsRoot = cur
			jjDir = candidate
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			return WorkspaceLayout{}, fmt.Errorf("stat %s: %w", candidate, err)
		}

		parent := filepath.Dir(cur)
		if parent == cur {
			return WorkspaceLayout{}, fmt.Errorf("%w: no .jj directory found at or above %s", ErrNotWorkspace, absStart)
		}
		cur = parent
	}

	evalJJDir, err := canonicalPath(jjDir)
	if err != nil {
		return WorkspaceLayout{}, fmt.Errorf("canonicalize %s: %w", jjDir, err)
	}

	repoDir, isSecondary, err := resolveJJRepoPath(evalJJDir)
	if err != nil {
		return WorkspaceLayout{}, err
	}

	colocated, gitDir, err := resolveColocatedGit(wsRoot)
	if err != nil {
		return WorkspaceLayout{}, err
	}

	return WorkspaceLayout{
		WorkspaceRoot: wsRoot,
		RepoDir:       repoDir,
		IsSecondary:   isSecondary,
		Colocated:     colocated,
		GitDir:        gitDir,
	}, nil
}

func resolveJJRepoPath(jjDir string) (repoDir string, isSecondary bool, err error) {
	repoPtr := filepath.Join(jjDir, "repo")
	info, err := os.Stat(repoPtr)
	if err != nil {
		return "", false, fmt.Errorf("stat %s: %w", repoPtr, err)
	}

	if info.IsDir() {
		resolved, err := canonicalPath(repoPtr)
		if err != nil {
			return "", false, fmt.Errorf("canonicalize %s: %w", repoPtr, err)
		}
		return resolved, false, nil
	}

	data, err := os.ReadFile(repoPtr)
	if err != nil {
		return "", false, fmt.Errorf("read secondary workspace repo pointer %s: %w", repoPtr, err)
	}
	target := strings.TrimSpace(string(data))
	if target == "" {
		return "", false, fmt.Errorf("empty .jj/repo pointer file at %s", repoPtr)
	}

	targetPath := filepath.FromSlash(target)
	if !filepath.IsAbs(targetPath) {
		targetPath = filepath.Join(jjDir, targetPath)
	}
	targetPath = filepath.Clean(targetPath)

	targetInfo, err := os.Stat(targetPath)
	if err != nil {
		return "", false, fmt.Errorf("resolve secondary .jj/repo target %q from %s: %w", target, repoPtr, err)
	}
	if !targetInfo.IsDir() {
		return "", false, fmt.Errorf("resolved .jj/repo target %s is not a directory", targetPath)
	}

	resolved, err := canonicalPath(targetPath)
	if err != nil {
		return "", false, fmt.Errorf("canonicalize resolved .jj/repo target %s: %w", targetPath, err)
	}
	return resolved, true, nil
}

func resolveColocatedGit(wsRoot string) (colocated bool, gitDir string, err error) {
	gitPath := filepath.Join(wsRoot, ".git")
	info, err := os.Stat(gitPath)
	if errors.Is(err, os.ErrNotExist) {
		return false, "", nil
	}
	if err != nil {
		return false, "", fmt.Errorf("stat %s: %w", gitPath, err)
	}

	if info.IsDir() {
		resolved, err := canonicalPath(gitPath)
		if err != nil {
			return false, "", fmt.Errorf("canonicalize %s: %w", gitPath, err)
		}
		return true, resolved, nil
	}

	data, err := os.ReadFile(gitPath)
	if err != nil {
		return false, "", fmt.Errorf("read gitdir pointer file %s: %w", gitPath, err)
	}

	line := strings.TrimSpace(string(data))
	if idx := strings.IndexAny(line, "\r\n"); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	rest, ok := strings.CutPrefix(line, "gitdir:")
	if !ok {
		return false, "", fmt.Errorf("invalid .git pointer file at %s: missing \"gitdir:\" prefix", gitPath)
	}
	target := strings.TrimSpace(rest)
	if target == "" {
		return false, "", fmt.Errorf("invalid .git pointer file at %s: empty gitdir target", gitPath)
	}

	targetPath := filepath.FromSlash(target)
	if !filepath.IsAbs(targetPath) {
		targetPath = filepath.Join(wsRoot, targetPath)
	}
	targetPath = filepath.Clean(targetPath)

	targetInfo, err := os.Stat(targetPath)
	if err != nil {
		return false, "", fmt.Errorf("resolve .git gitdir target %q from %s: %w", target, gitPath, err)
	}
	if !targetInfo.IsDir() {
		return false, "", fmt.Errorf("resolved .git gitdir target %s is not a directory", targetPath)
	}

	resolved, err := canonicalPath(targetPath)
	if err != nil {
		return false, "", fmt.Errorf("canonicalize resolved .git gitdir target %s: %w", targetPath, err)
	}
	return true, resolved, nil
}

func canonicalPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	eval, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	return filepath.Clean(eval), nil
}
