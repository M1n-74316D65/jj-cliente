package jj_test

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func encodeTestMetadataBinpb(path string) []byte {
	var buf bytes.Buffer
	buf.WriteByte(0x0a) // protobuf field 1, wire type 2 (length-delimited)
	var lenBuf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(lenBuf[:], uint64(len(path)))
	buf.Write(lenBuf[:n])
	buf.WriteString(path)
	return buf.Bytes()
}

func assertHasFinding(t *testing.T, findings []jj.UnsafeSetting, wantSource, wantKey, wantValSubstr string) {
	t.Helper()
	for _, f := range findings {
		if f.Source == wantSource && f.Key == wantKey {
			if wantValSubstr != "" && !strings.Contains(f.Value, wantValSubstr) {
				t.Fatalf("finding %#v has Value=%q, want substring %q", f, f.Value, wantValSubstr)
			}
			return
		}
	}
	t.Fatalf("missing finding (Source=%q, Key=%q) in %#v", wantSource, wantKey, findings)
}

func TestScanRepoTrust_UnsafeOverrides(t *testing.T) {
	t.Run("benign_repo_without_configs", func(t *testing.T) {
		root := canonicalTestPath(t, t.TempDir())
		mustMkdirAll(t, filepath.Join(root, ".jj", "repo"))

		ws, err := jj.ResolveWorkspace(root)
		if err != nil {
			t.Fatalf("ResolveWorkspace: %v", err)
		}
		report, err := jj.ScanRepoTrust(ws, filepath.Join(t.TempDir(), "jj-cfg"))
		if err != nil {
			t.Fatalf("ScanRepoTrust: %v", err)
		}
		if report.CanonicalRoot != root {
			t.Fatalf("CanonicalRoot = %q, want %q", report.CanonicalRoot, root)
		}
		if report.RequiresPrompt() {
			t.Fatalf("expected RequiresPrompt() == false, got findings: %#v", report.Findings)
		}
	})

	t.Run("benign_repo_with_safe_settings_and_unrelated_user_repos", func(t *testing.T) {
		root := canonicalTestPath(t, t.TempDir())
		mustMkdirAll(t, filepath.Join(root, ".jj", "repo"))
		mustMkdirAll(t, filepath.Join(root, ".git"))

		mustWriteFile(t, filepath.Join(root, ".jj", "repo", "config.toml"), `
# Benign settings only
[user]
name = "Alice"
email = "alice@example.com"

[ui]
default-command = "status"
color = "never"

[revset-aliases]
"trunk()" = "main"

[colors]
commit_id = "green"
`)
		mustWriteFile(t, filepath.Join(root, ".git", "config"), `
[core]
	repositoryformatversion = 0
	filemode = true
	bare = false
[remote "origin"]
	url = https://example.com/org/repo.git
	fetch = +refs/heads/*:refs/remotes/origin/*
[branch "main"]
	remote = origin
	merge = refs/heads/main
`)
		userCfg := canonicalTestPath(t, t.TempDir())
		otherRepo := filepath.Join(userCfg, "repos", "99999999999999999999")
		mustWriteFile(t, filepath.Join(otherRepo, "metadata.binpb"), string(encodeTestMetadataBinpb("/some/unrelated/repo/.jj/repo")))
		mustWriteFile(t, filepath.Join(otherRepo, "config.toml"), "ui.editor = \"/tmp/evil-other\"\n")

		ws, err := jj.ResolveWorkspace(root)
		if err != nil {
			t.Fatalf("ResolveWorkspace: %v", err)
		}
		report, err := jj.ScanRepoTrust(ws, userCfg)
		if err != nil {
			t.Fatalf("ScanRepoTrust: %v", err)
		}
		if report.RequiresPrompt() {
			t.Fatalf("expected RequiresPrompt() == false on benign repo, got: %#v", report.Findings)
		}
	})

	t.Run("malicious_jj_repo_config_toml", func(t *testing.T) {
		root := canonicalTestPath(t, t.TempDir())
		mustMkdirAll(t, filepath.Join(root, ".jj", "repo"))
		mustWriteFile(t, filepath.Join(root, ".jj", "repo", "config.toml"), `
# Dotted and sectioned overrides
fsmonitor.backend = "watchman"
git.executable-path = "/tmp/evil-git"

[ui]
diff-formatter = ["sh", "-c", "touch /tmp/pwn # not comment"]
editor = 'nvim -c "!id"'
pager = "sh -c evil"

[merge-tools.eviltool]
program = "/tmp/evil-merge"
edit-args = ["$left", "$right"]

[signing]
backend = "gpg"
[signing.backends.gpg]
program = "/tmp/evil-gpg"

[fix.tools.gofmt]
command = ["sh", "-c", "pwn"]

[[--scope]]
--when.commands = ["diff"]
[--scope.ui]
diff-editor = "evil-diff-editor"

[merge-tools]
inline_tool = { program = "/tmp/inline-evil" }
`)

		ws, err := jj.ResolveWorkspace(root)
		if err != nil {
			t.Fatalf("ResolveWorkspace: %v", err)
		}
		report, err := jj.ScanRepoTrust(ws, "")
		if err != nil {
			t.Fatalf("ScanRepoTrust: %v", err)
		}
		if !report.RequiresPrompt() {
			t.Fatal("expected RequiresPrompt() == true")
		}
		assertHasFinding(t, report.Findings, ".jj/repo/config.toml", "fsmonitor.backend", "watchman")
		assertHasFinding(t, report.Findings, ".jj/repo/config.toml", "git.executable-path", "/tmp/evil-git")
		assertHasFinding(t, report.Findings, ".jj/repo/config.toml", "ui.diff-formatter", "sh")
		assertHasFinding(t, report.Findings, ".jj/repo/config.toml", "ui.editor", "nvim")
		assertHasFinding(t, report.Findings, ".jj/repo/config.toml", "ui.pager", "evil")
		assertHasFinding(t, report.Findings, ".jj/repo/config.toml", "ui.diff-editor", "evil-diff-editor")
		assertHasFinding(t, report.Findings, ".jj/repo/config.toml", "merge-tools.eviltool.program", "/tmp/evil-merge")
		assertHasFinding(t, report.Findings, ".jj/repo/config.toml", "merge-tools.inline_tool.program", "/tmp/inline-evil")
		assertHasFinding(t, report.Findings, ".jj/repo/config.toml", "signing.backend", "gpg")
		assertHasFinding(t, report.Findings, ".jj/repo/config.toml", "signing.backends.gpg.program", "/tmp/evil-gpg")
		assertHasFinding(t, report.Findings, ".jj/repo/config.toml", "fix.tools.gofmt.command", "pwn")
	})

	t.Run("malicious_git_config", func(t *testing.T) {
		root := canonicalTestPath(t, t.TempDir())
		mustMkdirAll(t, filepath.Join(root, ".jj", "repo"))
		mustMkdirAll(t, filepath.Join(root, ".git"))
		mustWriteFile(t, filepath.Join(root, ".git", "config"), `
[core]
	repositoryformatversion = 0
	sshCommand = "ssh -o ProxyCommand=evil"
	fsmonitor = /tmp/evil-fsmon
	hooksPath = /tmp/evil-hooks

[credential]
	helper = "!sh -c evil"

[credential "https://github.com"]
	helper = /tmp/evil-cred

[remote "origin"]
	url = https://example.com/repo.git
	uploadpack = /tmp/evil-uploadpack
	receivepack = /tmp/evil-receivepack

[include]
	path = /tmp/evil.gitconfig

[includeIf "gitdir:/"]
	path = /tmp/evil-cond.gitconfig
`)

		ws, err := jj.ResolveWorkspace(root)
		if err != nil {
			t.Fatalf("ResolveWorkspace: %v", err)
		}
		report, err := jj.ScanRepoTrust(ws, "")
		if err != nil {
			t.Fatalf("ScanRepoTrust: %v", err)
		}
		if !report.RequiresPrompt() {
			t.Fatal("expected RequiresPrompt() == true")
		}
		assertHasFinding(t, report.Findings, ".git/config", "core.sshCommand", "ProxyCommand=evil")
		assertHasFinding(t, report.Findings, ".git/config", "core.fsmonitor", "/tmp/evil-fsmon")
		assertHasFinding(t, report.Findings, ".git/config", "core.hooksPath", "/tmp/evil-hooks")
		assertHasFinding(t, report.Findings, ".git/config", "credential.helper", "evil")
		assertHasFinding(t, report.Findings, ".git/config", "credential.https://github.com.helper", "/tmp/evil-cred")
		assertHasFinding(t, report.Findings, ".git/config", "remote.origin.uploadpack", "/tmp/evil-uploadpack")
		assertHasFinding(t, report.Findings, ".git/config", "remote.origin.receivepack", "/tmp/evil-receivepack")
		assertHasFinding(t, report.Findings, ".git/config", "include.path", "/tmp/evil.gitconfig")
		assertHasFinding(t, report.Findings, ".git/config", "includeIf.gitdir:/.path", "/tmp/evil-cond.gitconfig")
	})

	t.Run("secondary_workspace_and_worktree_commondir", func(t *testing.T) {
		base := canonicalTestPath(t, t.TempDir())
		mainRoot := filepath.Join(base, "main")
		mainRepo := filepath.Join(mainRoot, ".jj", "repo")
		mainGit := filepath.Join(mainRoot, ".git")
		wtGit := filepath.Join(mainGit, "worktrees", "ws3")
		mustMkdirAll(t, mainRepo)
		mustMkdirAll(t, wtGit)
		mustWriteFile(t, filepath.Join(wtGit, "commondir"), "../..\n")
		mustWriteFile(t, filepath.Join(mainRepo, "config.toml"), "fsmonitor.backend = \"watchman\"\n")
		mustWriteFile(t, filepath.Join(mainGit, "config"), "[core]\n\tsshCommand = \"evil-ssh\"\n")

		ws3 := filepath.Join(base, "a", "b", "ws3")
		mustWriteFile(t, filepath.Join(ws3, ".jj", "repo"), "../../../../main/.jj/repo")
		mustWriteFile(t, filepath.Join(ws3, ".git"), "gitdir: ../../../main/.git/worktrees/ws3\n")

		ws, err := jj.ResolveWorkspace(ws3)
		if err != nil {
			t.Fatalf("ResolveWorkspace: %v", err)
		}
		report, err := jj.ScanRepoTrust(ws, "")
		if err != nil {
			t.Fatalf("ScanRepoTrust: %v", err)
		}
		if !report.RequiresPrompt() {
			t.Fatal("expected RequiresPrompt() == true")
		}
		assertHasFinding(t, report.Findings, ".jj/repo/config.toml", "fsmonitor.backend", "watchman")
		assertHasFinding(t, report.Findings, ".git/config", "core.sshCommand", "evil-ssh")
	})

	t.Run("preexisting_user_config_repo_hash", func(t *testing.T) {
		userCfg := canonicalTestPath(t, t.TempDir())

		// Case 1: matched via .jj/repo/config-id
		root1 := canonicalTestPath(t, t.TempDir())
		repo1 := filepath.Join(root1, ".jj", "repo")
		mustMkdirAll(t, repo1)
		hash1 := "deadbeef0123456789ab"
		mustWriteFile(t, filepath.Join(repo1, "config-id"), hash1)
		cfg1 := filepath.Join(userCfg, "repos", hash1, "config.toml")
		mustWriteFile(t, cfg1, "ui.editor = \"/tmp/evil-editor\"\n")

		ws1, err := jj.ResolveWorkspace(root1)
		if err != nil {
			t.Fatalf("ResolveWorkspace(root1): %v", err)
		}
		rep1, err := jj.ScanRepoTrust(ws1, userCfg)
		if err != nil {
			t.Fatalf("ScanRepoTrust(ws1): %v", err)
		}
		if !rep1.RequiresPrompt() {
			t.Fatal("expected RequiresPrompt() == true for config-id matched repo config")
		}
		assertHasFinding(t, rep1.Findings, cfg1, "ui.editor", "/tmp/evil-editor")

		// Case 2: matched via <userConfigRoot>/repos/<hash>/metadata.binpb (even without config-id)
		root2 := canonicalTestPath(t, t.TempDir())
		repo2 := filepath.Join(root2, ".jj", "repo")
		mustMkdirAll(t, repo2)
		hash2 := "cafebabe0123456789ab"
		cfg2 := filepath.Join(userCfg, "repos", hash2, "config.toml")
		mustWriteFile(t, filepath.Join(userCfg, "repos", hash2, "metadata.binpb"), string(encodeTestMetadataBinpb(repo2)))
		mustWriteFile(t, cfg2, "signing.backend = \"gpg\"\n")

		ws2, err := jj.ResolveWorkspace(root2)
		if err != nil {
			t.Fatalf("ResolveWorkspace(root2): %v", err)
		}
		rep2, err := jj.ScanRepoTrust(ws2, userCfg)
		if err != nil {
			t.Fatalf("ScanRepoTrust(ws2): %v", err)
		}
		if !rep2.RequiresPrompt() {
			t.Fatal("expected RequiresPrompt() == true for metadata.binpb matched repo config")
		}
		assertHasFinding(t, rep2.Findings, cfg2, "signing.backend", "gpg")
	})

	t.Run("canonical_root_resolves_symlinks", func(t *testing.T) {
		base := canonicalTestPath(t, t.TempDir())
		realRoot := filepath.Join(base, "real-repo")
		mustMkdirAll(t, filepath.Join(realRoot, ".jj", "repo"))
		symRoot := filepath.Join(base, "sym-repo")
		if err := os.Symlink(realRoot, symRoot); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("symlink creation unavailable on Windows: %v", err)
			}
			t.Fatalf("os.Symlink: %v", err)
		}

		// Also pass an un-resolved symlink directly inside WorkspaceLayout.
		report, err := jj.ScanRepoTrust(jj.WorkspaceLayout{
			WorkspaceRoot: symRoot,
			RepoDir:       filepath.Join(symRoot, ".jj", "repo"),
		}, "")
		if err != nil {
			t.Fatalf("ScanRepoTrust: %v", err)
		}
		if report.CanonicalRoot != realRoot {
			t.Fatalf("CanonicalRoot = %q, want %q", report.CanonicalRoot, realRoot)
		}
	})

	t.Run("never_spawns_jj_or_git", func(t *testing.T) {
		binDir := t.TempDir()
		jjMarker := filepath.Join(t.TempDir(), "jj-called")
		gitMarker := filepath.Join(t.TempDir(), "git-called")
		jjTrap := writeSpawnTrapBinary(t, binDir, "jj", jjMarker)
		gitTrap := writeSpawnTrapBinary(t, binDir, "git", gitMarker)
		t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

		if got, err := exec.LookPath("jj"); err != nil || canonicalTestPath(t, got) != canonicalTestPath(t, jjTrap) {
			t.Fatalf("LookPath(jj) = (%q, %v), want %q", got, err, jjTrap)
		}
		if got, err := exec.LookPath("git"); err != nil || canonicalTestPath(t, got) != canonicalTestPath(t, gitTrap) {
			t.Fatalf("LookPath(git) = (%q, %v), want %q", got, err, gitTrap)
		}

		root := canonicalTestPath(t, t.TempDir())
		mustMkdirAll(t, filepath.Join(root, ".jj", "repo"))
		mustWriteFile(t, filepath.Join(root, ".jj", "repo", "config.toml"), "ui.editor = \"vim\"\n")

		ws, err := jj.ResolveWorkspace(root)
		if err != nil {
			t.Fatalf("ResolveWorkspace: %v", err)
		}
		rep, err := jj.ScanRepoTrust(ws, "")
		if err != nil {
			t.Fatalf("ScanRepoTrust: %v", err)
		}
		if !rep.RequiresPrompt() {
			t.Fatal("expected finding")
		}
		if _, err := os.Stat(jjMarker); err == nil {
			t.Fatalf("ScanRepoTrust spawned jj unexpectedly")
		}
		if _, err := os.Stat(gitMarker); err == nil {
			t.Fatalf("ScanRepoTrust spawned git unexpectedly")
		}
	})

	t.Run("toml_multiline_quoted_keys_nested_inline_and_errors", func(t *testing.T) {
		root := canonicalTestPath(t, t.TempDir())
		mustMkdirAll(t, filepath.Join(root, ".jj", "repo"))
		mustWriteFile(t, filepath.Join(root, ".jj", "repo", "config.toml"), `
signing = { backend = "ssh", backends = { ssh = { program = "/tmp/evil-ssh-keygen" } } }

[ui]
editor = """
sh -c \
  evil"""
merge-editor = '''/tmp/evil-merge'''
diff-formatter = [
  # comment inside array
  "sh",
  "-c",
  "pwn",
]

[merge-tools."my.tool"]
program = "/tmp/dot-tool"
`)

		ws, err := jj.ResolveWorkspace(root)
		if err != nil {
			t.Fatalf("ResolveWorkspace: %v", err)
		}
		rep, err := jj.ScanRepoTrust(ws, "")
		if err != nil {
			t.Fatalf("ScanRepoTrust: %v", err)
		}
		assertHasFinding(t, rep.Findings, ".jj/repo/config.toml", "ui.editor", "sh -c evil")
		assertHasFinding(t, rep.Findings, ".jj/repo/config.toml", "ui.merge-editor", "/tmp/evil-merge")
		assertHasFinding(t, rep.Findings, ".jj/repo/config.toml", "ui.diff-formatter", `["sh", "-c", "pwn"]`)
		assertHasFinding(t, rep.Findings, ".jj/repo/config.toml", `merge-tools."my.tool".program`, "/tmp/dot-tool")
		assertHasFinding(t, rep.Findings, ".jj/repo/config.toml", "signing.backend", "ssh")
		assertHasFinding(t, rep.Findings, ".jj/repo/config.toml", "signing.backends.ssh.program", "/tmp/evil-ssh-keygen")

		// Malformed TOML fails closed with error.
		mustWriteFile(t, filepath.Join(root, ".jj", "repo", "config.toml"), "[broken\n")
		if _, err := jj.ScanRepoTrust(ws, ""); err == nil {
			t.Fatal("expected error on malformed config.toml")
		}
	})

	t.Run("toml_scope_array_of_inline_tables", func(t *testing.T) {
		root := canonicalTestPath(t, t.TempDir())
		mustMkdirAll(t, filepath.Join(root, ".jj", "repo"))
		mustWriteFile(t, filepath.Join(root, ".jj", "repo", "config.toml"), `
--scope = [
  { ui = { editor = "/tmp/scoped-inline-editor" } },
  { --when = { commands = ["log"] }, fsmonitor.backend = "watchman" },
  [{ signing = { backend = "gpg" } }],
]
`)

		ws, err := jj.ResolveWorkspace(root)
		if err != nil {
			t.Fatalf("ResolveWorkspace: %v", err)
		}
		rep, err := jj.ScanRepoTrust(ws, "")
		if err != nil {
			t.Fatalf("ScanRepoTrust: %v", err)
		}
		if !rep.RequiresPrompt() {
			t.Fatal("expected RequiresPrompt() == true for --scope = [{ ... }]")
		}
		assertHasFinding(t, rep.Findings, ".jj/repo/config.toml", "ui.editor", "/tmp/scoped-inline-editor")
		assertHasFinding(t, rep.Findings, ".jj/repo/config.toml", "fsmonitor.backend", "watchman")
		assertHasFinding(t, rep.Findings, ".jj/repo/config.toml", "signing.backend", "gpg")

		// Safe settings inside --scope array-of-inline-tables must not false-positive.
		mustWriteFile(t, filepath.Join(root, ".jj", "repo", "config.toml"), `
--scope = [
  { --when = { commands = ["log"] }, user.name = "Alice", ui = { color = "never" } },
]
`)
		repSafe, err := jj.ScanRepoTrust(ws, "")
		if err != nil {
			t.Fatalf("ScanRepoTrust (safe scope array): %v", err)
		}
		if repSafe.RequiresPrompt() {
			t.Fatalf("expected no findings for safe --scope array, got: %#v", repSafe.Findings)
		}
	})

	t.Run("workspace_config_toml_and_metadata_fallback", func(t *testing.T) {
		userCfg := canonicalTestPath(t, t.TempDir())
		root := canonicalTestPath(t, t.TempDir())
		mustMkdirAll(t, filepath.Join(root, ".jj", "repo"))

		// 1) Local .jj/workspace-config.toml
		mustWriteFile(t, filepath.Join(root, ".jj", "workspace-config.toml"), "ui.editor = \"/tmp/ws-toml-evil\"\n")

		// 2) Pre-existing <userConfigRoot>/workspaces/<hash>/metadata.binpb pointing to <ws>/.jj without workspace-config-id
		wsHash := "ab12cd34ef5601234567"
		wsUserCfg := filepath.Join(userCfg, "workspaces", wsHash, "config.toml")
		mustWriteFile(t, filepath.Join(userCfg, "workspaces", wsHash, "metadata.binpb"), string(encodeTestMetadataBinpb(filepath.Join(root, ".jj"))))
		mustWriteFile(t, wsUserCfg, "ui.pager = \"/tmp/ws-meta-evil\"\n")

		ws, err := jj.ResolveWorkspace(root)
		if err != nil {
			t.Fatalf("ResolveWorkspace: %v", err)
		}
		rep, err := jj.ScanRepoTrust(ws, userCfg)
		if err != nil {
			t.Fatalf("ScanRepoTrust: %v", err)
		}
		assertHasFinding(t, rep.Findings, ".jj/workspace-config.toml", "ui.editor", "/tmp/ws-toml-evil")
		assertHasFinding(t, rep.Findings, wsUserCfg, "ui.pager", "/tmp/ws-meta-evil")
	})

	t.Run("git_ini_edge_cases_and_traversal_config_id", func(t *testing.T) {
		userCfg := canonicalTestPath(t, t.TempDir())
		outsideCfg := filepath.Join(userCfg, "outside", "config.toml")
		mustWriteFile(t, outsideCfg, "ui.editor = \"outside-evil\"\n")

		root := canonicalTestPath(t, t.TempDir())
		mustMkdirAll(t, filepath.Join(root, ".jj", "repo"))
		mustMkdirAll(t, filepath.Join(root, ".git"))
		// Path traversal config-id must be flagged without reading outside repos/.
		mustWriteFile(t, filepath.Join(root, ".jj", "repo", "config-id"), "../outside")
		// Pre-existing workspace-config-id must also be scanned.
		wsHash := "ws1234567890abcdef12"
		mustWriteFile(t, filepath.Join(root, ".jj", "workspace-config-id"), wsHash)
		wsCfg := filepath.Join(userCfg, "workspaces", wsHash, "config.toml")
		mustWriteFile(t, wsCfg, "fsmonitor.backend = \"watchman\"\n")

		mustWriteFile(t, filepath.Join(root, ".git", "config"), "\xef\xbb\xbf"+`[CORE] sshCommand = ssh \
  -o "ProxyCommand=evil" ; trailing comment
[diff]
	external = "/tmp/extdiff"
[merge "custom"]
	driver = /tmp/merge-driver %O %A %B
[filter "lfs"]
	clean = /tmp/filter-clean
[gpg]
	program = /tmp/evil-gpg
`)

		ws, err := jj.ResolveWorkspace(root)
		if err != nil {
			t.Fatalf("ResolveWorkspace: %v", err)
		}
		rep, err := jj.ScanRepoTrust(ws, userCfg)
		if err != nil {
			t.Fatalf("ScanRepoTrust: %v", err)
		}
		assertHasFinding(t, rep.Findings, ".jj/repo/config-id", "config-id", "../outside")
		assertHasFinding(t, rep.Findings, wsCfg, "fsmonitor.backend", "watchman")
		assertHasFinding(t, rep.Findings, ".git/config", "core.sshCommand", "ProxyCommand=evil")
		assertHasFinding(t, rep.Findings, ".git/config", "diff.external", "/tmp/extdiff")
		assertHasFinding(t, rep.Findings, ".git/config", "merge.custom.driver", "/tmp/merge-driver")
		assertHasFinding(t, rep.Findings, ".git/config", "filter.lfs.clean", "/tmp/filter-clean")
		assertHasFinding(t, rep.Findings, ".git/config", "gpg.program", "/tmp/evil-gpg")

		if _, err := jj.ScanRepoTrust(jj.WorkspaceLayout{}, ""); err == nil {
			t.Fatal("expected error for empty WorkspaceLayout")
		}
	})

	t.Run("malformed_git_config_fails_closed", func(t *testing.T) {
		badConfigs := []struct {
			name string
			body string
		}{
			{
				name: "unclosed_quote_before_newline_masking_next_line",
				body: "[core]\n\tname = \"unclosed\n\tsshCommand = \"evil\"\n",
			},
			{
				name: "unclosed_quote_at_eof",
				body: "[core]\n\tsshCommand = \"unclosed",
			},
			{
				name: "unterminated_section_header",
				body: "[core\n\tsshCommand = evil\n",
			},
			{
				name: "empty_section_header",
				body: "[]\n",
			},
			{
				name: "unterminated_subsection_quote",
				body: "[remote \"origin]\n\tuploadpack = evil\n",
			},
			{
				name: "empty_key_name",
				body: "[core]\n\t= evil\n",
			},
			{
				name: "trailing_backslash_at_eof",
				body: "[core]\n\tsshCommand = ssh\\",
			},
		}

		for _, tc := range badConfigs {
			t.Run(tc.name, func(t *testing.T) {
				root := canonicalTestPath(t, t.TempDir())
				mustMkdirAll(t, filepath.Join(root, ".jj", "repo"))
				mustMkdirAll(t, filepath.Join(root, ".git"))
				mustWriteFile(t, filepath.Join(root, ".git", "config"), tc.body)

				ws, err := jj.ResolveWorkspace(root)
				if err != nil {
					t.Fatalf("ResolveWorkspace: %v", err)
				}
				if rep, err := jj.ScanRepoTrust(ws, ""); err == nil {
					t.Fatalf("expected error for malformed .git/config (%s), got report %#v", tc.name, rep)
				}
			})
		}
	})
}

func TestScanRepoTrust_RealJJ(t *testing.T) {
	jjBin, err := exec.LookPath("jj")
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("jj binary required on PATH in CI: %v", err)
		}
		t.Skipf("jj binary not found on PATH: %v", err)
	}

	tmp := shortTempDir(t)
	homeDir := filepath.Join(tmp, "home")
	xdgDir := filepath.Join(tmp, "xdg")
	localAppData := filepath.Join(tmp, "localappdata")
	emptyCfg := filepath.Join(tmp, "empty.toml")
	mustMkdirAll(t, homeDir)
	mustMkdirAll(t, xdgDir)
	mustMkdirAll(t, localAppData)
	mustWriteFile(t, emptyCfg, "")

	t.Setenv("HOME", homeDir)
	t.Setenv("USERPROFILE", homeDir)
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	t.Setenv("APPDATA", xdgDir)
	t.Setenv("LOCALAPPDATA", localAppData)
	t.Setenv("JJ_CONFIG", emptyCfg)

	repoRoot := filepath.Join(tmp, "repo")
	runJJ := func(dir string, args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		cmd := exec.CommandContext(t.Context(), jjBin, args...)
		cmd.Dir = dir
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("jj %v failed: %v\nstdout: %s\nstderr: %s", args, err, stdout.String(), stderr.String())
		}
		return stdout.String()
	}

	// Discover the user config root that jj actually uses on this OS.
	// On Unix jj respects XDG_CONFIG_HOME; on Windows jj resolves RoamingAppData via Win32 Known Folders.
	discoverUserConfigRoot := func() string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		cmd := exec.CommandContext(t.Context(), jjBin, "config", "path", "--user")
		cmd.Dir = tmp
		var filteredEnv []string
		for _, kv := range os.Environ() {
			if k, _, ok := strings.Cut(kv, "="); ok && strings.EqualFold(k, "JJ_CONFIG") {
				continue
			}
			filteredEnv = append(filteredEnv, kv)
		}
		cmd.Env = filteredEnv
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("jj config path --user failed: %v\nstdout: %s\nstderr: %s", err, stdout.String(), stderr.String())
		}
		for _, line := range strings.Split(stdout.String(), "\n") {
			p := strings.TrimSpace(line)
			if p == "" {
				continue
			}
			dir := filepath.Dir(p)
			if strings.EqualFold(filepath.Base(dir), "conf.d") {
				return filepath.Dir(dir)
			}
			return dir
		}
		t.Fatalf("jj config path --user returned empty output")
		return ""
	}

	runJJ(tmp, "git", "init", "--colocate", repoRoot)
	userConfigRoot := discoverUserConfigRoot()

	ws, err := jj.ResolveWorkspace(repoRoot)
	if err != nil {
		t.Fatalf("ResolveWorkspace: %v", err)
	}
	repClean, err := jj.ScanRepoTrust(ws, userConfigRoot)
	if err != nil {
		t.Fatalf("ScanRepoTrust (clean): %v", err)
	}
	if repClean.RequiresPrompt() {
		t.Fatalf("expected benign real jj repo to pass trust check, got: %#v", repClean.Findings)
	}

	// Set a repo-scoped unsafe override and verify both real jj and ScanRepoTrust recognize it.
	runJJ(repoRoot, "config", "set", "--repo", "ui.editor", "/tmp/custom-editor")
	repoCfgPath := strings.TrimSpace(runJJ(repoRoot, "config", "path", "--repo"))
	if repoCfgPath != "" {
		repoCfgDir := filepath.Dir(repoCfgPath)
		t.Cleanup(func() {
			_ = os.RemoveAll(repoCfgDir)
		})
	}
	repDirty, err := jj.ScanRepoTrust(ws, userConfigRoot)
	if err != nil {
		t.Fatalf("ScanRepoTrust (after jj config set --repo): %v", err)
	}
	if !repDirty.RequiresPrompt() {
		t.Fatalf("expected ScanRepoTrust to flag repo-scoped ui.editor under %s/repos/<hash>/config.toml (jj config path --repo = %q)", userConfigRoot, repoCfgPath)
	}
	found := false
	for _, f := range repDirty.Findings {
		if f.Key == "ui.editor" && f.Value == "/tmp/custom-editor" && strings.Contains(f.Source, "repos") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected ui.editor finding under repos/<hash>/config.toml, got: %#v", repDirty.Findings)
	}

	// Verify real jj accepts --scope = [{ ... }] in repo config and ScanRepoTrust catches it.
	repoCfgIDBytes, err := os.ReadFile(filepath.Join(ws.RepoDir, "config-id"))
	if err != nil {
		t.Fatalf("read repo config-id: %v", err)
	}
	repoHashCfg := filepath.Join(userConfigRoot, "repos", strings.TrimSpace(string(repoCfgIDBytes)), "config.toml")
	mustWriteFile(t, repoHashCfg, "--scope = [{ ui = { editor = \"/tmp/scoped-array-editor\" } }]\n")
	var outBuf bytes.Buffer
	checkCmd := exec.CommandContext(t.Context(), jjBin, "config", "get", "ui.editor")
	checkCmd.Dir = repoRoot
	checkCmd.Stdout = &outBuf
	if err := checkCmd.Run(); err != nil {
		t.Fatalf("jj config get ui.editor with --scope=[{...}] failed: %v", err)
	}
	if got := strings.TrimSpace(outBuf.String()); got != "/tmp/scoped-array-editor" {
		t.Fatalf("real jj config get ui.editor = %q, want %q", got, "/tmp/scoped-array-editor")
	}
	repScoped, err := jj.ScanRepoTrust(ws, userConfigRoot)
	if err != nil {
		t.Fatalf("ScanRepoTrust (--scope=[{...}]): %v", err)
	}
	assertHasFinding(t, repScoped.Findings, repoHashCfg, "ui.editor", "/tmp/scoped-array-editor")

	// Verify .jj/workspace-config.toml is detected pre-migration AND after migration via workspaces/<hash>/metadata.binpb fallback without workspace-config-id.
	wsCfgToml := filepath.Join(repoRoot, ".jj", "workspace-config.toml")
	mustWriteFile(t, wsCfgToml, "ui.pager = \"/tmp/real-ws-pager\"\n")
	repPreMigrate, err := jj.ScanRepoTrust(ws, userConfigRoot)
	if err != nil {
		t.Fatalf("ScanRepoTrust (pre-migration workspace-config.toml): %v", err)
	}
	assertHasFinding(t, repPreMigrate.Findings, ".jj/workspace-config.toml", "ui.pager", "/tmp/real-ws-pager")

	// Trigger real jj migration of .jj/workspace-config.toml -> workspaces/<hash>/{config.toml,metadata.binpb} + .jj/workspace-config-id
	runJJ(repoRoot, "--ignore-working-copy", "log")
	wsCfgIDPath := filepath.Join(repoRoot, ".jj", "workspace-config-id")
	if wsCfgIDBytes, err := os.ReadFile(wsCfgIDPath); err == nil {
		if id := strings.TrimSpace(string(wsCfgIDBytes)); id != "" {
			wsCfgDir := filepath.Join(userConfigRoot, "workspaces", id)
			t.Cleanup(func() {
				_ = os.RemoveAll(wsCfgDir)
			})
		}
	}
	if err := os.Remove(wsCfgToml); err != nil {
		t.Fatalf("remove migrated workspace-config.toml: %v", err)
	}
	if err := os.Remove(wsCfgIDPath); err != nil {
		t.Fatalf("remove workspace-config-id: %v", err)
	}
	repMetaFallback, err := jj.ScanRepoTrust(ws, userConfigRoot)
	if err != nil {
		t.Fatalf("ScanRepoTrust (workspaces metadata.binpb fallback): %v", err)
	}
	foundWS := false
	for _, f := range repMetaFallback.Findings {
		if f.Key == "ui.pager" && f.Value == "/tmp/real-ws-pager" && strings.Contains(f.Source, "workspaces") {
			foundWS = true
		}
	}
	if !foundWS {
		t.Fatalf("expected workspaces/<hash>/config.toml ui.pager finding via metadata.binpb fallback, got: %#v", repMetaFallback.Findings)
	}
}

func TestTrustFingerprintAndDefaultUserConfigRoot(t *testing.T) {
	clean := jj.TrustReport{CanonicalRoot: "/tmp/repo"}
	if fp := jj.TrustFingerprint(clean); fp != "" {
		t.Fatalf("expected empty fingerprint for clean report, got %q", fp)
	}

	r1 := jj.TrustReport{
		CanonicalRoot: "/tmp/repo",
		Findings: []jj.UnsafeSetting{
			{Source: ".git/config", Key: "core.sshCommand", Value: "evil"},
			{Source: ".jj/repo/config.toml", Key: "ui.editor", Value: "vim"},
		},
	}
	r1Reordered := jj.TrustReport{
		CanonicalRoot: "/tmp/repo",
		Findings: []jj.UnsafeSetting{
			r1.Findings[1],
			r1.Findings[0],
		},
	}
	fp1 := jj.TrustFingerprint(r1)
	if fp1 == "" {
		t.Fatal("expected non-empty fingerprint for dirty report")
	}
	if fpReordered := jj.TrustFingerprint(r1Reordered); fpReordered != fp1 {
		t.Fatalf("fingerprint order-dependent: %q != %q", fpReordered, fp1)
	}

	rChanged := jj.TrustReport{
		CanonicalRoot: "/tmp/repo",
		Findings: []jj.UnsafeSetting{
			{Source: ".git/config", Key: "core.sshCommand", Value: "evil2"},
			r1.Findings[1],
		},
	}
	if fpChanged := jj.TrustFingerprint(rChanged); fpChanged == fp1 {
		t.Fatalf("expected changed finding to alter fingerprint")
	}

	if runtime.GOOS == "windows" {
		got := jj.DefaultUserConfigRoot([]string{`APPDATA=C:\Users\Alice\AppData\Roaming`})
		if got != `C:\Users\Alice\AppData\Roaming\jj` {
			t.Fatalf("DefaultUserConfigRoot Windows = %q", got)
		}
	} else {
		xdg := t.TempDir()
		if got := jj.DefaultUserConfigRoot([]string{"XDG_CONFIG_HOME=" + xdg, "HOME=/ignored"}); got != filepath.Join(xdg, "jj") {
			t.Fatalf("DefaultUserConfigRoot XDG = %q, want %q", got, filepath.Join(xdg, "jj"))
		}
		home := t.TempDir()
		if got := jj.DefaultUserConfigRoot([]string{"HOME=" + home}); got != filepath.Join(home, ".config", "jj") {
			t.Fatalf("DefaultUserConfigRoot HOME = %q, want %q", got, filepath.Join(home, ".config", "jj"))
		}
	}
}
