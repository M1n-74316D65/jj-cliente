# M0 Foundations Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build and verify `jj-cliente`'s pure-Go `jj` backend, trust scanner, workspace/colocated `.git` resolver, multiplexed interactive + `diff-dump` bridge, `PATH` discovery, minimal app/askpass entrypoints, real-`jj` e2e suite, and 3-OS GitHub Actions CI.

**Architecture:** `internal/jj` and `internal/bridge` stay 100% independent of MyGo (`CGO_ENABLED=0`), communicating via typed `Result{Stdout, Stderr}` invocations, TOML-escaped `--config` flags, process-group cancellation, and a short-path token-authenticated socket plus stdout-streamed `diff-dump`. `cmd/jj-cliente` mounts a minimal MyGo `v1.0.0-beta.7` native window to prove headless testing, Linux Xvfb startup, and `< 20 MB` release binary size gates before M1 UI work begins. *(Scope note: M0–M5 are split into one plan per milestone; this document covers M0 only.)*

**Tech Stack:** Go `1.27.3`, `github.com/egoist/mygo v1.0.0-beta.7`, `jj >= 0.48.0`, GitHub Actions (`ubuntu-latest`, `macos-latest`, `windows-latest`).

**Spec:** [docs/superpowers/specs/2026-12-08-jj-cliente-design.md](../specs/2026-12-08-jj-cliente-design.md)

## Global Constraints

- Go `1.27.3` minimum (`CGO_ENABLED=0` for all desktop builds and tests).
- Pin exact `github.com/egoist/mygo v1.0.0-beta.7` and `tool github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.7` in `go.mod` (never `@latest`).
- Module `github.com/M1n-74316D65/jj-cliente`; `mygo.json` sets `name: "jj-cliente"`, `slug: "jj-cliente"`, `identifier: "io.github.m1n74316d65.jjcliente"`, `license: "Apache-2.0"`, `main: "./cmd/jj-cliente"`, `out: "build"`.
- Strict `jj >= 0.48.0` semver floor; Linux `GTK >= 4.14`; release binary `< 20 MB` (`-trimpath -s -w -tags mygo_noinspector`).
- `internal/jj`, `internal/graph`, and `internal/bridge` MUST NEVER import `github.com/egoist/mygo`.
- Never mutate `~/.config/jj/` or repo config files; pass safety overrides per invocation.
- Never log secrets to stdout/stderr, Command Log, or crash dumps; zero credential buffers after use.

## Review Focus

1. **Nested secondary workspace `.jj/repo` pointer & colocated `.git` worktree file:** Deep relative `.jj/repo` (`../../../../main/.jj/repo`) resolves without `ENOTDIR`, and colocated `.git` pointer resolves `gitdir:` (`Task 3` `TestResolveWorkspace_SecondaryPointerAndColocatedWorktree`, `Task 8` `TestE2E_M0Foundations`).
2. **Untrusted repo override detection before spawning `jj`:** Malicious `.jj/repo/config.toml` (`fsmonitor.backend`, `ui.diff-formatter`, `git.executable-path`, `signing.*`, `fix.tools.*`), `.git/config` (`core.sshCommand`, `credential.helper`, `remote.*.uploadpack`, `include.*`), and pre-existing user repo hash configs trigger `RequiresPrompt() == true` (`Task 3` `TestScanRepoTrust_UnsafeOverrides`).
3. **Conflicted/nullable bookmarks, multi-workspace `working_copies`, divergent `change_offset`, & `\x1f` inside descriptions:** Decoding `target: [null, "<h1>", "<h2>"]`, `working_copies.map`, `/0`/`/1` offsets, and escaped `\u001f` in commit descriptions never fails (`Task 5` `TestParseLog_MultiWorkspaceDivergentAndDelimiter`, `TestParseBookmarks_ConflictedAndNullTargets`).
4. **Leaked `JJ_CLIENTE_SOCK` on GUI start, long `TMPDIR` > 104 B socket path, invalid `JJ_CLIENTE_TOKEN`, & modal cancel/close deadlock:** Starting `jj-cliente /path/to/repo` ignores leaked socket env; sockets stay `< 100` bytes; bad tokens fail auth; cancelling `ctx` unblocks a hanging bridge handler immediately (`Task 6` `TestBridge_SocketAuthShortPathAndCancelDeadlock`, `Task 8` `TestGUIStartup_IgnoresLeakedSocketEnv`).
5. **Grandchild process leak on Cancel & `exit 0` warnings solely on `stderr`:** Cancelling `Runner` kills spawned grandchild processes cleanly (`Setpgid`/Job Object), and `exit 0` `git push --dry-run` / `snapshot >1 MiB` / concurrent-op messages populate `Result.Stderr` (`Task 4` `TestRunner_ProcessGroupKillAndExit0Stderr`).

---

## File Structure

```text
jj-cliente/
  go.mod / go.sum                    # Go 1.27.3 module, pinned mygo v1.0.0-beta.7 + tool directive
  mygo.json                          # MyGo app manifest (Apache-2.0, ./cmd/jj-cliente)
  LICENSE / README.md / CONTRIBUTING.md / .gitignore
  internal/jj/
    doc.go                           # Package doc
    boundary_test.go                 # Fails if internal/{jj,graph,bridge} ever imports mygo
    toml.go / toml_test.go           # Strict TOML string/array serializer for --config flags
    version.go / version_test.go     # jj --version parser & >=0.48.0 gate
    workspace.go / workspace_test.go # .jj/repo pointer & colocated .git resolver
    trust.go / trust_test.go         # Pre-flight .jj/repo/config.toml & .git/config scanner
    proc_unix.go / proc_windows.go   # Setpgid/-pgid kill; Windows Job Object & HideWindow
    errors.go / errors_test.go       # 0.48.0 stderr error & exit-0 warning classifier
    runner.go / runner_test.go       # Runner interface (Read/Write/Stream -> Result) & ExecRunner
    templates.go                     # Slim list, details, files, bookmarks, op log, evolog templates
    parse_log.go / parse_log_test.go # NDJSON/\x1f commit row parser w/ change_offset
    parse_bookmarks.go / parse_bookmarks_test.go # Nullable []*string target parser
    parse_op.go / parse_op_test.go   # OpEntry parser (username/hostname)
    parse_files.go / parse_files_test.go # DiffFile parser (source path, conflict_side_count)
  internal/graph/
    doc.go                           # Placeholder package for M1 boundary verification
  internal/bridge/
    doc.go                           # Package doc
    auth_unix.go / auth_windows.go   # Short <100B socket, peer UID check / Windows DACL + token fallback
    diffdump.go / diffdump_test.go   # Non-interactive diff-dump reader (Abs + Lstat + symlinks)
    bridge.go / bridge_test.go       # Multiplexed Server/RunTool, StripEnv, ToolConfig, askpass stdout
  internal/fakejj/
    fakejj.go                        # Scripted in-memory Runner for fast tests
  internal/app/
    path.go / path_unix.go / path_windows.go / path_test.go # Login-shell & prefix PATH resolution
  cmd/jj-cliente/
    main.go / main_test.go           # GUI startup (strips leaked env, checks jj version) & --jj-tool dispatch
  cmd/jj-cliente-askpass/
    main.go                          # Dedicated GIT_ASKPASS / SSH_ASKPASS entrypoint
  e2e/
    fixtures_test.go / m0_test.go    # Real-jj temp-repo integration harness across 3 OSes
  .github/workflows/ci.yml           # 3 OS x jj {0.48.0, latest}, vet, race tests, size & Xvfb smoke
```

---

### Task 1: Module, `mygo.json`, Repo Docs, & Zero-MyGo Boundary Test

**Files:**
- Create: `go.mod`, `go.sum`, `mygo.json`, `LICENSE`, `.gitignore`, `README.md`, `CONTRIBUTING.md`
- Create: `internal/jj/doc.go`, `internal/graph/doc.go`, `internal/bridge/doc.go`
- Test: `internal/jj/boundary_test.go`

**Interfaces:**
- Produces: module `github.com/M1n-74316D65/jj-cliente` pinned to `github.com/egoist/mygo v1.0.0-beta.7`, Apache-2.0 `LICENSE`, root `mygo.json`, and automated import boundary check covering `internal/jj`, `internal/graph`, and `internal/bridge`.

- [ ] **Step 1: Write failing boundary test `internal/jj/boundary_test.go`**

```go
package jj_test

import (
	"os/exec"
	"strings"
	"testing"
)

func TestZeroMyGoBoundary(t *testing.T) {
	pkgs := []string{
		"github.com/M1n-74316D65/jj-cliente/internal/jj",
		"github.com/M1n-74316D65/jj-cliente/internal/graph",
		"github.com/M1n-74316D65/jj-cliente/internal/bridge",
	}
	out, err := exec.Command("go", append([]string{"list", "-f", `{{.ImportPath}} {{join .Deps " "}} {{join .TestDeps " "}}`}, pkgs...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("go list failed: %v\n%s", err, out)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if strings.Contains(line, "github.com/egoist/mygo") {
			t.Fatalf("MyGo dependency forbidden in core packages: %s", line)
		}
	}
}
```

- [ ] **Step 2: Run test to verify it fails before `go.mod` exists**

Run: `GOTOOLCHAIN=go1.27.3 go test ./internal/jj`  
Expected: FAIL with missing `go.mod` / no module in directory.

- [ ] **Step 3: Initialize module, MyGo manifest, Apache-2.0 docs, and package stubs**

Run:
```bash
export GOTOOLCHAIN=go1.27.3
go mod init github.com/M1n-74316D65/jj-cliente
go mod edit -go=1.27.3
go get github.com/egoist/mygo@v1.0.0-beta.7
go get -tool github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.7
```
Create `mygo.json` (`name: "jj-cliente"`, `slug: "jj-cliente"`, `identifier: "io.github.m1n74316d65.jjcliente"`, `version: "0.1.0"`, `license: "Apache-2.0"`, `main: "./cmd/jj-cliente"`, `out: "build"`), standard Apache-2.0 `LICENSE`, `.gitignore` (`build/`, `*.exe`, `.mygo/`, `crash.log`), concise `README.md` (listing Go `1.27.3+`, `jj >= 0.48.0`, Linux `GTK >= 4.14` prerequisites), `CONTRIBUTING.md`, and `doc.go` in `internal/jj`, `internal/graph`, `internal/bridge`.

- [ ] **Step 4: Run test and MyGo CLI check to verify pass**

Run: `GOTOOLCHAIN=go1.27.3 go test -v ./internal/jj && GOTOOLCHAIN=go1.27.3 go tool mygo version`  
Expected: PASS (`TestZeroMyGoBoundary`) and `mygo` CLI prints `v1.0.0-beta.7`.

- [ ] **Step 5: Commit**

```bash
git add go.mod go.sum mygo.json LICENSE .gitignore README.md CONTRIBUTING.md internal/jj/doc.go internal/jj/boundary_test.go internal/graph/doc.go internal/bridge/doc.go
git commit -m "chore(m0): initialize module, mygo.json, Apache-2.0 docs, and boundary test"
```

---

### Task 2: Strict TOML Config Serializer & `jj >= 0.48.0` Semver Gate

**Files:**
- Create: `internal/jj/toml.go`, `internal/jj/version.go`
- Test: `internal/jj/toml_test.go`, `internal/jj/version_test.go`

**Interfaces:**
- Consumes: Task 1 module.
- Produces (`package jj`):
  - `func FormatTOMLString(s string) string`
  - `func FormatTOMLArray(items []string) string`
  - `func ConfigStringArgs(key, rawValue string) []string`
  - `func ConfigArrayArgs(key string, rawValues []string) []string`
  - `func ConfigKV(key, tomlLiteral string) []string`
  - `type Version struct { Major, Minor, Patch int; Raw string }`
  - `var MinVersion = Version{Major: 0, Minor: 48, Patch: 0}`
  - `func ParseVersion(output string) (Version, error)`
  - `func (v Version) AtLeast(min Version) bool`
  - `func (v Version) String() string`
  - `func CheckBinaryVersion(ctx context.Context, bin string) (Version, error)`

- [ ] **Step 1: Write failing tests in `internal/jj/toml_test.go` and `internal/jj/version_test.go`**

Assert in `toml_test.go`:
- ``FormatTOMLString(`C:\Users\Alice\jj-cliente.exe`)`` returns `` `"C:\\Users\\Alice\\jj-cliente.exe"` ``.
- `FormatTOMLString("a\"b\n\t<>&")` escapes `\`, `"`, `\n`, `\r`, `\t`, control chars without HTML-escaping `<>&` as `\u003c`, and `FormatTOMLArray` produces valid TOML `["...","..."]` for `--config ui.editor=[...]`.
- Passing ``ConfigStringArgs("ui.editor", `C:\Dir\a "b".exe`)`` to real `jj` (or TOML validator when `jj` on `PATH`) does not yield `TOML parse error`.

Assert in `version_test.go`:
- `ParseVersion("jj 0.48.0-7c41378fab\n")` → `{0, 48, 0, "jj 0.48.0-7c41378fab"}`, `AtLeast(MinVersion) == true`.
- `ParseVersion("jj 0.47.9")` → `AtLeast(MinVersion) == false`.
- `ParseVersion("jj 1.0.0")` → `AtLeast(MinVersion) == true`; `ParseVersion("git 2.40")` returns error.
- `CheckBinaryVersion` rejects a script echoing `jj 0.47.0` and accepts `0.48.0`.

- [ ] **Step 2: Run tests to verify failure**

Run: `GOTOOLCHAIN=go1.27.3 go test ./internal/jj`  
Expected: FAIL with undefined `FormatTOMLString`, `ParseVersion`.

- [ ] **Step 3: Implement `internal/jj/toml.go` and `internal/jj/version.go`**

Implement exact TOML 1.0 basic-string quoting (escaping `\`, `"`, `\b`, `\t`, `\n`, `\f`, `\r`, and `< 0x20` / `0x7f` via `\u00XX`) in `toml.go`, plus `ParseVersion` / `CheckBinaryVersion` executing `<bin> --version` in `version.go`.

- [ ] **Step 4: Run tests to verify pass**

Run: `GOTOOLCHAIN=go1.27.3 go test -v -run 'Test.*TOML|Test.*Version' ./internal/jj`  
Expected: PASS on all cases.

- [ ] **Step 5: Commit**

```bash
git add internal/jj/toml.go internal/jj/toml_test.go internal/jj/version.go internal/jj/version_test.go
git commit -m "feat(jj): add TOML config escaping and jj >= 0.48.0 version gate"
```

---

### Task 3: Workspace / Colocated `.git` Resolver & Untrusted Repo Trust Scanner

**Files:**
- Create: `internal/jj/workspace.go`, `internal/jj/trust.go`
- Test: `internal/jj/workspace_test.go`, `internal/jj/trust_test.go`

**Interfaces:**
- Consumes: Task 1 module.
- Produces (`package jj`):
  - `type WorkspaceLayout struct { WorkspaceRoot, RepoDir string; IsSecondary, Colocated bool; GitDir string }`
  - `func ResolveWorkspace(startDir string) (WorkspaceLayout, error)`
  - `type UnsafeSetting struct { Source, Key, Value string }`
  - `type TrustReport struct { CanonicalRoot string; Findings []UnsafeSetting }`
  - `func (r TrustReport) RequiresPrompt() bool`
  - `func ScanRepoTrust(ws WorkspaceLayout, userConfigRoot string) (TrustReport, error)`

- [ ] **Step 1: Write failing tests covering Review Focus #1 & #2**

In `internal/jj/workspace_test.go` (`TestResolveWorkspace_SecondaryPointerAndColocatedWorktree`):
- Primary repo with `.jj/repo/` dir and `.git/` dir → `IsSecondary=false`, `Colocated=true`, `RepoDir == filepath.Join(root, ".jj", "repo")`.
- Deeply nested secondary workspace (`ws3`) whose `.jj/repo` is a regular file containing `../../../../main/.jj/repo` → `IsSecondary=true`, `RepoDir == filepath.Join(mainRoot, ".jj", "repo")`, zero `ENOTDIR`.
- Git worktree where `.git` is a file containing `gitdir: ../main/.git/worktrees/ws3` → `Colocated=true`, `GitDir` resolves relative target.
- Missing `.jj` returns clear error.

In `internal/jj/trust_test.go` (`TestScanRepoTrust_UnsafeOverrides`):
- Benign repo (`.jj/repo` with no `config.toml`, no `.git/config`) → `RequiresPrompt() == false`.
- Malicious `.jj/repo/config.toml` setting `fsmonitor.backend = "watchman"`, `ui.diff-formatter = ["sh", ...]`, `git.executable-path`, `merge-tools.*`, `ui.editor`, `signing.*`, or `fix.tools.*` → flagged with `Source: ".jj/repo/config.toml"`.
- Malicious `.git/config` setting `[core] sshCommand = "..."`, `fsmonitor = "..."`, `[credential] helper = "..."`, `[remote "origin"] uploadpack = "..."`, or `[include] path = "..."` → flagged with `Source: ".git/config"`.
- Pre-existing repo config under `<userConfigRoot>/repos/<hash>/config.toml` containing unsafe keys is also surfaced.
- Never spawns `jj` during `ResolveWorkspace` or `ScanRepoTrust`.

- [ ] **Step 2: Run tests to verify failure**

Run: `GOTOOLCHAIN=go1.27.3 go test ./internal/jj`  
Expected: FAIL with undefined `ResolveWorkspace`, `ScanRepoTrust`.

- [ ] **Step 3: Implement `internal/jj/workspace.go` and `internal/jj/trust.go`**

Walk parents from `startDir` checking `.jj` with `os.Stat` (no `jj` exec); resolve `.jj/repo` pointer files relative to `.jj/`, and `.git` `gitdir:` files relative to workspace root. In `trust.go`, scan raw config files line/section-wise (INI sections for `.git/config`, TOML sections/dotted keys for `config.toml`) against the unsafe-key allow/deny list without invoking external tools.

- [ ] **Step 4: Run tests to verify pass**

Run: `GOTOOLCHAIN=go1.27.3 go test -v -run 'TestResolveWorkspace|TestScanRepoTrust' ./internal/jj`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/jj/workspace.go internal/jj/workspace_test.go internal/jj/trust.go internal/jj/trust_test.go
git commit -m "feat(jj): resolve workspace .jj/repo pointers, colocated .git, and untrusted configs"
```

---

### Task 4: `jj.Runner`, Process-Group Cancel, Windows `HideWindow`, & `0.48.0` Error/Warning Classifier

**Files:**
- Create: `internal/jj/runner.go`, `internal/jj/proc_unix.go`, `internal/jj/proc_windows.go`, `internal/jj/errors.go`
- Test: `internal/jj/runner_test.go`, `internal/jj/errors_test.go`

**Interfaces:**
- Consumes: Task 2 (`ConfigKV`, `ConfigStringArgs`), Task 3.
- Produces (`package jj`):
  - `type Result struct { Stdout, Stderr []byte; Command string; Duration time.Duration }`
  - `type Invocation struct { Timestamp time.Time; Args []string; Duration time.Duration; ExitCode int; Stderr string }`
  - `type StreamFunc func(line []byte) error`
  - `type Runner interface { Read(ctx context.Context, args ...string) (Result, error); Write(ctx context.Context, args ...string) (Result, error); Stream(ctx context.Context, fn StreamFunc, args ...string) (Result, error) }`
  - `type ExecRunner struct { Bin, Repo, GitBin string; ExtraEnv []string; ReadOnlyAtOp bool; OnRecord func(Invocation) }`
  - `type ErrorKind int` (`ErrUnknown`, `ErrStaleWorkingCopy`, `ErrImmutable`, `ErrRevset`, `ErrDivergent`, `ErrEmptyDescriptionPush`, `ErrPartialResolveCancel`, `ErrUnchangedResolveOutput`, `ErrAuthRequired`, `ErrReadOnlyAtOp`)
  - `type CLIError struct { Kind ErrorKind; Args []string; ExitCode int; Stderr string }` (`func (e *CLIError) Error() string`)
  - `type WarningKind int` (`WarnConcurrentOp`, `WarnSnapshotRefusedSize`, `WarnBookmarkConflict`, `WarnNothingToDescribe`)
  - `func ClassifyError(args []string, code int, stderr string) *CLIError`
  - `func ClassifyWarnings(stderr string) []WarningKind`

- [ ] **Step 1: Write failing tests covering Review Focus #5**

In `internal/jj/runner_test.go` (`TestRunner_ProcessGroupKillAndExit0Stderr`, using small helper shell scripts in `t.TempDir()` on Unix / `go` helper or batch):
- `ExecRunner.Read` injects `--ignore-working-copy`, `--color=never`, `--no-pager`, `-R`, `ui.log-word-wrap=false`, `ui.paginate=never`, `ui.graph.style=curved`, `fsmonitor.backend=none`, `ui.diff-formatter=:git`, and `git.executable-path`.
- `ExecRunner.Read` on an `exit 0` command writing ONLY to `stderr` (`Dry-run requested, not pushing.` / `Warning: Refused to snapshot some files:`) returns `Result{Stdout: [], Stderr: <non-empty>}` and invokes `OnRecord` with exact duration, exit code `0`, and stderr.
- `ExecRunner.Write` returns `*CLIError{Kind: ErrReadOnlyAtOp}` without spawning any process when `ReadOnlyAtOp == true`.
- `ExecRunner.Stream` emits lines incrementally and stops immediately on `ctx` cancel.
- Cancelling `ctx` on a `Read` wrapper script that spawns a background child sleeping `30s` kills the entire process group (verifying the grandchild PID exits `< 1s`, no leaked child).

In `internal/jj/errors_test.go`:
- Table tests mapping exact verified `0.48.0` stderr strings:
  - `The working copy is stale` → `ErrStaleWorkingCopy`
  - `Commit ... is immutable` / `The root commit 000000000000 is immutable` → `ErrImmutable`
  - `Revision \`nosuch\` doesn't exist` / `Revset \`...\` didn't resolve to any revisions` / `Failed to parse revset: Syntax error` / `resolved to more than one revision` → `ErrRevset`
  - `Change ID ... is divergent` → `ErrDivergent`
  - `Won't push commit ... since it has no description` → `ErrEmptyDescriptionPush`
  - `Stopped due to error after resolving 1 conflicts` → `ErrPartialResolveCancel`
  - `The output file is either unchanged or empty after the editor quit` → `ErrUnchangedResolveOutput`
- Table tests mapping `ClassifyWarnings` (`Concurrent modification detected`, `Warning: Refused to snapshot`, `Hint: Some bookmarks have conflicts`, `No revisions to describe.`).

- [ ] **Step 2: Run tests and cross-vet Windows to verify failure**

Run: `GOTOOLCHAIN=go1.27.3 go test ./internal/jj`  
Expected: FAIL with undefined `ExecRunner`, `ClassifyError`.

- [ ] **Step 3: Implement `runner.go`, `proc_unix.go`, `proc_windows.go`, and `errors.go`**

Ensure `proc_unix.go` configures `Setpgid: true` and kills `-pid` (`SIGTERM` 50 ms grace then `SIGKILL`) on `ctx.Done()`; `proc_windows.go` sets `HideWindow: true` and `CREATE_UNICODE_ENVIRONMENT`, assigns the child handle to a `windows.CreateJobObject` configured with `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` (`golang.org/x/sys/windows`, already in `go.mod` via `mygo`), and closes/terminates the job handle on `ctx.Done()`.

- [ ] **Step 4: Run tests and Windows `go vet` to verify pass**

Run: `GOTOOLCHAIN=go1.27.3 go test -race -v -run 'TestRunner|TestClassify' ./internal/jj && GOTOOLCHAIN=go1.27.3 GOOS=windows go vet ./internal/jj`  
Expected: PASS with zero race warnings and Windows vet clean.

- [ ] **Step 5: Commit**

```bash
git add internal/jj/runner.go internal/jj/proc_unix.go internal/jj/proc_windows.go internal/jj/errors.go internal/jj/runner_test.go internal/jj/errors_test.go
git commit -m "feat(jj): add Runner with exit-0 stderr, PG kill, HideWindow, and 0.48 error classifier"
```

---

### Task 5: Versioned Templates, JSON Parsers, & `internal/fakejj`

**Files:**
- Create: `internal/jj/templates.go`, `internal/jj/parse_log.go`, `internal/jj/parse_bookmarks.go`, `internal/jj/parse_op.go`, `internal/jj/parse_files.go`, `internal/fakejj/fakejj.go`
- Test: `internal/jj/parse_log_test.go`, `internal/jj/parse_bookmarks_test.go`, `internal/jj/parse_op_test.go`, `internal/jj/parse_files_test.go`

**Interfaces:**
- Consumes: Task 2 (`Version`), Task 4 (`Runner`, `Result`, `StreamFunc`).
- Produces:
  - `internal/jj` templates: `ListTemplate(v Version) string`, `DetailsTemplate(v Version) string`, `FilesTemplate(v Version) string`, `BookmarkTemplate(v Version) string`, `OpLogTemplate(v Version) string`, `EvologTemplate(v Version) string`
  - `internal/jj` types & parsers:
    - `type Signature struct { Name, Email, Timestamp string }`
    - `type Shortest struct { Prefix, Rest string }`
    - `type BookmarkRef struct { Name, Remote string; Target, TrackingTarget []*string; Conflict, Present, Tracked, Synced bool; AheadCount *int }`
    - `type TagRef struct { Name string; Target []*string }`
    - `type CommitNode struct { CommitID, ChangeID string; ChangeOffset *int; Parents []string; Subject string; Author Signature; ChangeShort, CommitShort Shortest; LocalBookmarks, RemoteBookmarks []BookmarkRef; Tags []TagRef; WorkingCopies []string; Empty, Conflict, Immutable, WC, Divergent, Hidden bool }`
    - `type LogRow struct { Graph string; Below []string; CommitNode }` (`func (r LogRow) Key() string`)
    - `type OpEntry struct { ID string; Parents []string; Time struct { Start, End string }; Description, Hostname, Username, WorkspaceName string; IsSnapshot bool }`
    - `type DiffFile struct { Path, Status, SourcePath string; Conflict bool; ConflictSides int; FileType string; Executable bool }`
    - `func ParseLog(out []byte) ([]LogRow, error)` & `func ParseLogLine(line []byte) (*LogRow, error)`
    - `func ParseBookmarks(out []byte) ([]BookmarkRef, error)`
    - `func ParseOpLog(out []byte) ([]OpEntry, error)`
    - `func ParseDiffFiles(out []byte) ([]DiffFile, error)`
  - `internal/fakejj`: `type Runner struct { ... }` implementing `jj.Runner`, recording `Calls [][]string` and returning scripted `Read`/`Write`/`Stream` outputs.

- [ ] **Step 1: Write failing parser tests covering Review Focus #3**

Assert:
- `TestParseLog_MultiWorkspaceDivergentAndDelimiter`: parses graphed `\x1f` rows + elided `Below` (`~`, `├─╮`), divergent commits (`ChangeOffset: 0` / `1`), multi-workspace `WorkingCopies: ["ws1", "ws2"]`, JSON descriptions containing escaped `\u001f`, and verifies `Row.Key()` returns `CommitID`.
- `TestParseBookmarks_ConflictedAndNullTargets`: decodes `target: ["<h1>", "<h2>", null]` with `nil` element preserved (distinct from `""`), `Conflict: true`, `AheadCount: nil` on untracked remotes vs `*int` when tracked.
- `TestParseOpLog`: decodes `username`, `hostname`, `is_snapshot`, `workspace_name` (does not expect `user` or `tags`).
- `TestParseDiffFiles`: decodes `added`, `removed`, `modified`, `renamed` (`SourcePath != Path`), `Conflict: true`, `ConflictSides: 3`, `FileType: "symlink"`, `Executable: true`.

- [ ] **Step 2: Run tests to verify failure**

Run: `GOTOOLCHAIN=go1.27.3 go test ./internal/jj ./internal/fakejj`  
Expected: FAIL with missing types/functions.

- [ ] **Step 3: Implement `templates.go`, `parse_*.go`, and `internal/fakejj/fakejj.go`**

Match exact Revision 2 templates (`working_copies.map(|w| w.name())`, `if(divergent, change_offset, null)`, guarded `if(remote && tracked, tracking_ahead_count)`, `--no-graph`-compatible NDJSON parsing).

- [ ] **Step 4: Run tests and boundary test to verify pass**

Run: `GOTOOLCHAIN=go1.27.3 go test -race -v ./internal/jj ./internal/fakejj`  
Expected: PASS including `TestZeroMyGoBoundary`.

- [ ] **Step 5: Commit**

```bash
git add internal/jj/templates.go internal/jj/parse_*.go internal/fakejj/fakejj.go
git commit -m "feat(jj): add versioned templates, parsers, and fakejj runner"
```

---

### Task 6: Multiplexed Bridge Server/Client & Non-Interactive `diff-dump`

**Files:**
- Create: `internal/bridge/bridge.go`, `internal/bridge/auth_unix.go`, `internal/bridge/auth_windows.go`, `internal/bridge/diffdump.go`
- Test: `internal/bridge/bridge_test.go`, `internal/bridge/diffdump_test.go`

**Interfaces:**
- Consumes: Task 2 (`FormatTOMLString`, `FormatTOMLArray`), Task 1 zero-MyGo constraint.
- Produces (`package bridge`):
  - `const EnvSock = "JJ_CLIENTE_SOCK"`, `const EnvToken = "JJ_CLIENTE_TOKEN"`, `const EnvRequestID = "JJ_CLIENTE_REQ"`
  - `type Request struct { Token, RequestID, RepoID, Kind string; Args []string }`
  - `type Response struct { OK bool; Value string; Error string }`
  - `type Server struct { Path, Token string; ... }`
  - `func Listen(ctx context.Context, shortDir string, handle func(context.Context, Request) Response) (*Server, error)`
  - `func (s *Server) Close() error`
  - `func RunTool(kind string, args []string) int`
  - `func ToolConfig(exe string) []string`
  - `func StripEnv(env []string) []string`
  - `type DiffEntry struct { Path string; LeftMode, RightMode os.FileMode; LeftLink, RightLink string; LeftData, RightData []byte; IsSymlink bool }`
  - `func RunDiffDump(leftDir, rightDir string, w io.Writer) error`
  - `func DecodeDiffDump(r io.Reader) ([]DiffEntry, error)`

- [ ] **Step 1: Write failing tests covering Review Focus #4 (`bridge_test.go`, `diffdump_test.go`)**

Assert:
- `TestBridge_SocketAuthShortPathAndCancelDeadlock`:
  - `Listen(ctx, longTempDir, ...)` falls back / constructs `< 100`-byte socket path on Unix (`len(srv.Path) < 100`).
  - Connecting directly with wrong or empty `Token` fails (`OK == false` / connection rejected).
  - Concurrent `diffedit` / `editor` requests route cleanly with `RequestID`.
  - When `handle` blocks waiting on user confirmation and parent `ctx` cancels (simulating window close), `Server.Close()` / `ctx` cancel unblocks `handle` and causes `call` to fail/exit non-zero immediately without hanging.
  - `askpass` request (`Response{OK: true, Value: "s3cr3t"}`) returns exit 0 and writes `"s3cr3t\n"` to tool output without panicking on empty `Error`.
  - ``ToolConfig(`C:\Program Files\jj-cliente\jj-cliente.exe`)`` generates valid TOML escaping both `merge-tools.jj-cliente.*` (`diff-args` calling `--jj-tool diff-dump`) and `ui.editor`.
  - `StripEnv` removes `JJ_CLIENTE_SOCK`, `JJ_CLIENTE_TOKEN`, `JJ_CLIENTE_REQ`, `GIT_ASKPASS`, `SSH_ASKPASS`.
- `TestDiffDump_RelativeArgsSymlinksExecBinary`:
  - Runs `RunDiffDump("left", "right", &buf)` inside a temp cwd with symlinks (`os.Symlink` target outside root — must NOT dereference target!), `0755` executable bit change, added/deleted files, and raw binary NUL bytes (`0x00 0xff`), then verifies `DecodeDiffDump` reproduces exact modes, link targets, and binary bytes.

- [ ] **Step 2: Run tests to verify failure**

Run: `GOTOOLCHAIN=go1.27.3 go test ./internal/bridge`  
Expected: FAIL with missing functions/types.

- [ ] **Step 3: Implement `bridge.go`, `auth_unix.go`, `auth_windows.go`, and `diffdump.go`**

Use `os.MkdirTemp("", "jjc-")` / `/tmp` fallback matching MyGo `single_instance.go` `< 100` B `sun_path`; `crypto/rand` 32-byte hex `Token`; `SO_PEERCRED` (`unix`) / `LOCAL_PEERCRED` (`darwin`) UID check in `auth_unix.go`; `AF_UNIX` + Windows DACL fallback in `auth_windows.go`; `os.Lstat` walk in `diffdump.go` omitting `JJ-INSTRUCTIONS`.

- [ ] **Step 4: Run tests and boundary test across GOOS to verify pass**

Run: `GOTOOLCHAIN=go1.27.3 go test -race -v ./internal/bridge ./internal/jj && GOTOOLCHAIN=go1.27.3 GOOS=windows go vet ./internal/bridge && GOTOOLCHAIN=go1.27.3 GOOS=darwin go vet ./internal/bridge`  
Expected: PASS on all platforms and zero MyGo boundary violations.

- [ ] **Step 5: Commit**

```bash
git add internal/bridge/
git commit -m "feat(bridge): add token-auth multiplexed bridge and non-interactive diff-dump"
```

---

### Task 7: Login-Shell & Prefix `PATH` Discovery (`internal/app`)

**Files:**
- Create: `internal/app/path.go`, `internal/app/path_unix.go`, `internal/app/path_windows.go`
- Test: `internal/app/path_test.go`

**Interfaces:**
- Produces (`package app`):
  - `func ResolveUserPATH(baseEnv []string) string` (deduplicated `PATH` combining existing env, login-shell probe on Unix with a `1.5s` timeout, and standard Homebrew/Cargo/local/Windows tool dirs)
  - `func FindJJBinary(userPATH string) (string, error)`

- [ ] **Step 1: Write failing tests in `internal/app/path_test.go`**

Assert:
- Given empty/minimal `launchd` `baseEnv` (`PATH=/usr/bin:/bin`), `ResolveUserPATH` prepends/appends non-empty discovered/standard paths cleanly without duplicates, and recovers `jj` placed in a temp dir injected via mocked shell or PATH entry via `FindJJBinary`.
- Login shell probe respects timeout (e.g., hanging shell does not block GUI startup past deadline).

- [ ] **Step 2: Run tests to verify failure**

Run: `GOTOOLCHAIN=go1.27.3 go test ./internal/app`  
Expected: FAIL with undefined `ResolveUserPATH`.

- [ ] **Step 3: Implement `path.go`, `path_unix.go`, and `path_windows.go`**

In `path_unix.go`, run the user's `$SHELL -l -c 'printf %s "$PATH"'` (`ctx` bounded to `1.5s`, falling back on timeout/error) and append `/opt/homebrew/bin`, `/usr/local/bin`, `~/.cargo/bin`, `~/.local/bin`; in `path_windows.go`, append Cargo/Scoop/WinGet/Program Files defaults. `path.go` preserves order, deduplicates via `filepath.Clean`, and checks executable presence via `exec.LookPath` under the resolved `PATH`.

- [ ] **Step 4: Run tests and cross-vet to verify pass**

Run: `GOTOOLCHAIN=go1.27.3 go test -race -v ./internal/app && GOTOOLCHAIN=go1.27.3 GOOS=windows go vet ./internal/app && GOTOOLCHAIN=go1.27.3 GOOS=darwin go vet ./internal/app`  
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/app/path*.go
git commit -m "feat(app): add login-shell and standard-prefix PATH discovery"
```

---

### Task 8: Minimal Entrypoints (`jj-cliente`, `jj-cliente-askpass`) & Real-`jj` M0 E2E Harness

**Files:**
- Create: `cmd/jj-cliente/main.go`, `cmd/jj-cliente-askpass/main.go`
- Test: `cmd/jj-cliente/main_test.go`, `e2e/fixtures_test.go`, `e2e/m0_test.go`

**Interfaces:**
- Consumes: Task 2 (`CheckBinaryVersion`), Task 3 (`ResolveWorkspace`, `ScanRepoTrust`), Task 4 (`ExecRunner`), Task 5 (`ListTemplate`, `ParseLog`, `ParseBookmarks`), Task 6 (`bridge.Listen`, `RunTool`, `RunDiffDump`, `ToolConfig`, `StripEnv`), Task 7 (`ResolveUserPATH`, `FindJJBinary`).
- Produces:
  - Binary `cmd/jj-cliente`: handles `--version`, `--jj-tool <diffedit|merge|editor|diff-dump> ...`, and GUI mode (strips leaked `JJ_CLIENTE_*`/`*_ASKPASS` via `prepareGUIEnv`, resolves `PATH`, checks `jj >= 0.48.0`, opens minimal MyGo `v1.0.0-beta.7` native `smokeView(jjStatus string)` window).
  - Companion binary `cmd/jj-cliente-askpass`: delegates `os.Args[1:]` to `bridge.RunTool("askpass", ...)`.
  - Real-`jj` integration suite `e2e/m0_test.go` backed by `e2e/fixtures_test.go`.

- [ ] **Step 1: Write failing entrypoint & M0 e2e tests (`cmd/jj-cliente/main_test.go`, `e2e/m0_test.go`)**

Assert in `cmd/jj-cliente/main_test.go`:
- `TestGUIStartup_IgnoresLeakedSocketEnv`: `prepareGUIEnv([]string{...})` strips leaked `JJ_CLIENTE_SOCK`, `JJ_CLIENTE_TOKEN`, `JJ_CLIENTE_REQ`, `GIT_ASKPASS`, `SSH_ASKPASS`; `runCLI([]string{"/path/to/repo"}, ...)` does NOT invoke askpass/tool mode.
- `runCLI([]string{"--version"}, ...)` prints app version (`v0.1.0`) and `jj` status cleanly.
- `TestSmokeView_Tester`: headless `ui.NewTester(smokeView("jj 0.48.0"), 640, 420)` renders `"jj-cliente"` + `"jj 0.48.0"` with `len(tt.Untracked()) == 0`.

Assert in `e2e/m0_test.go` (using real `jj` on `PATH`; `t.Skip` only if `jj` missing locally, never when `CI=true`):
- **Workspace + Trust + Log E2E (`TestE2E_M0Foundations`):**
  1. Creates temp colocated repo + bare remote + conflicted 2-commit merge + divergent change + conflicted bookmark + secondary workspace (`jj workspace add`).
  2. Verifies `CheckBinaryVersion` passes (`>= 0.48.0`), `ResolveWorkspace` finds parent `.jj/repo` from secondary workspace + colocated `.git`, and `ScanRepoTrust` catches injected `.jj/repo/config.toml` `fsmonitor.backend` / `.git/config` `core.sshCommand`.
  3. Verifies `ExecRunner` + `ListTemplate` + `ParseLog` decodes `WorkingCopies`, `ChangeOffset`, conflicted `BookmarkRef` (`[]*string`), and `jj git push --dry-run` `Result.Stderr` on `exit 0`.
  4. Verifies `jj util snapshot` reflects external `git commit` in colocated repo.
- **Bridge E2E (`TestE2E_SplitAndDiffDump`):** Builds `cmd/jj-cliente`, executes real `jj split --tool jj-cliente` (apply keeping 1 file, cancel verifying `opID` unchanged), and executes real `jj diff --tool jj-cliente` invoking `--jj-tool diff-dump` on a merge commit (verifying `DecodeDiffDump` receives left/right merge files).
- **Windows-specific check (`TestE2E_WindowsBridgeAndQuoting`):** Skips unless `runtime.GOOS == "windows"`; verifies `ExecRunner` on Windows runs `AF_UNIX` (or fallback) bridge end to end with `HideWindow: true` and paths containing backslashes + spaces.

- [ ] **Step 2: Run tests to verify failure**

Run: `GOTOOLCHAIN=go1.27.3 go test ./cmd/... ./e2e/...`  
Expected: FAIL with missing packages/entrypoints.

- [ ] **Step 3: Implement `cmd/jj-cliente/main.go`, `cmd/jj-cliente-askpass/main.go`, and `e2e/fixtures_test.go`**

In `cmd/jj-cliente/main.go`, implement `prepareGUIEnv(env []string) []string`, `smokeView(jjStatus string) func()` (`ui.Column` displaying `"jj-cliente"` + status via `ui.Text`), and `runCLI(args []string, env []string, stdout, stderr io.Writer) int` (before `mygo.App.Run()` so `--version` and `--jj-tool` never initialize GUI backends). In `e2e/fixtures_test.go`, implement isolated temp-repo helpers setting `JJ_CONFIG` cleanly without touching `$HOME/.config/jj`.

- [ ] **Step 4: Run tests, vets, & release binary size check to verify pass**

Run:
```bash
export GOTOOLCHAIN=go1.27.3 PATH="/tmp/jjbin:$PATH"
CI=true go test -race -v ./internal/... ./cmd/... ./e2e/...
CGO_ENABLED=0 go test ./internal/... ./cmd/... ./e2e/...
go tool mygo vet .
for os in linux windows darwin; do
  CGO_ENABLED=0 GOOS=$os GOARCH=$( [ $os = darwin ] && echo arm64 || echo amd64 ) \
    go build -trimpath -tags mygo_noinspector -ldflags "-s -w" -o "/tmp/m0-check-$os" ./cmd/jj-cliente
done
ls -la /tmp/m0-check-*
```
Verify each release binary is `< 20 MB` (`20971520` bytes), remove `/tmp/m0-check-*`, and verify `ui.NewTester` has 0 untracked reads.

- [ ] **Step 5: Commit**

```bash
git add cmd/jj-cliente/ cmd/jj-cliente-askpass/ e2e/
git commit -m "feat(m0): add cli/askpass entrypoints and real-jj cross-OS e2e harness"
```

---

### Task 9: 3-OS GitHub Actions CI Workflow

**Files:**
- Create: `.github/workflows/ci.yml`

**Interfaces:**
- Consumes: Tasks 1–8 (`go.mod`, `./...`, `./e2e/...`, `cmd/jj-cliente`).
- Produces: Automated CI gating Linux/macOS/Windows × `jj` `{0.48.0, latest}`, nightly `jj main` job, 3-GOOS vet, tests (`-race` on Unix + `CGO_ENABLED=0` across all 3 OSes), `< 20 MB` release size gate, and Linux Xvfb launch smoke test.

- [ ] **Step 1: Write workflow `.github/workflows/ci.yml` covering all 3 OSes**

Include jobs:
1. `test` matrix: `os: [ubuntu-latest, macos-latest, windows-latest]` × `jj: ["0.48.0", "latest"]` — setup Go `1.27.3`, download pinned/latest `jj` release asset per OS (`musl` Linux, `apple-darwin` macOS, `pc-windows-msvc` Windows), run `CGO_ENABLED=0 go test -count=1 ./...` on all 3 OSes (and `go test -race -count=1 ./...` on `ubuntu-latest` / `macos-latest`), build `CGO_ENABLED=0 go build -trimpath -tags mygo_noinspector -ldflags "-s -w"` for `cmd/jj-cliente` and assert `< 20971520` bytes.
2. `vet`: run `GOOS={linux,darwin,windows} CGO_ENABLED=0 go vet ./...` and `go tool mygo vet .`.
3. `xvfb-smoke` (on `ubuntu-latest`): install `xvfb libgtk-4-1 libgl1-mesa-dri`, run `cmd/jj-cliente` under `xvfb-run` verifying clean launch without crash.
4. `nightly-jj-main` (scheduled cron): install latest `jj` from source/nightly to catch upstream breaking CLI/template changes early.

- [ ] **Step 2: Validate CI YAML syntax & structure locally**

Run: `python3 -c 'import yaml; d = yaml.safe_load(open(".github/workflows/ci.yml")); assert "jobs" in d and len(d["jobs"]) >= 3; print("OK", list(d["jobs"]))'`  
Expected: `OK ['test', 'vet', 'xvfb-smoke', 'nightly-jj-main']`.

- [ ] **Step 3: Run full M0 verification suite one final time**

Run:
```bash
export GOTOOLCHAIN=go1.27.3 PATH="/tmp/jjbin:$PATH"
CGO_ENABLED=0 go vet ./... && GOOS=windows CGO_ENABLED=0 go vet ./... && GOOS=darwin CGO_ENABLED=0 go vet ./...
go tool mygo vet .
CGO_ENABLED=0 go test -count=1 ./... && go test -race -count=1 ./...
```
Expected: All vets and tests PASS, `0` failures.

- [ ] **Step 4: Commit**

```bash
git add .github/workflows/ci.yml
git commit -m "ci(m0): add 3-OS x jj {0.48.0, latest} CI workflow with size and Xvfb gates"
```
