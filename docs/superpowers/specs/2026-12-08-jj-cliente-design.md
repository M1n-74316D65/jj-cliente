# jj-cliente Design Specification

**Date:** 2026-12-08  
**Repository:** `github.com/M1n-74316D65/jj-cliente`  
**Status:** Approved baseline (derived from Revision 2 of the architecture plan and verified audit)

---

## 1. Intent & Why

Build a fast, responsive, native desktop GUI for Jujutsu (`jj`) in pure Go using MyGo (`package ui`). Many VCS GUIs either wrap Electron/webview stacks with heavy memory overhead or hide `jj`'s distinctive model behind Git analogies (`stage`, `branch`, `stash`). `jj-cliente` surfaces `jj`'s native model directly — change IDs alongside commit IDs (with divergence offsets), first-class conflicts, immutable revisions, revsets, and the operation log time machine — while showing every verbatim `jj` CLI command it runs so the interface both protects and teaches the user.

---

## 2. Goals, Non-Goals, & Anti-Goals

### Goals (v1.0 — Option B Trimmed Scope)
1. **Fast revision browsing:** Stream revset-filtered logs (`StdoutPipe` NDJSON), render accurate elided/curved DAG lanes (`\x1f` graph spans + `ui.Painter`), inspect commit details, file metadata, and split/unified diffs (`DiffView`).
2. **Everyday `jj` workflows without a terminal:** `new` (single & multi-parent merges, `-A`/`-B`), `edit`, `describe` (`⌘S`), `commit` (`⌘↵` on `@`), `abandon`, `duplicate`, `revert`, `restore`, `parallelize`, `simplify-parents`, dialog & drag-and-drop `rebase`, `squash`, divergence triage (`jj converge` / `interdiff`), bookmarks CRUD + conflict resolution, remotes (`fetch` / `push` w/ `--dry-run` preview), and `undo` / `redo` / `op restore` / `op revert`.
3. **Interactive editing without terminal TUIs:** Host hunk-level + live-editable diff editing (`split`, `squash -i`, `restore -i`, `diffedit`), 2-way & 3+-side conflict resolution (`jj resolve` / `:editor`), multi-section commit description editing (`ui.editor`), and remote askpass (`GIT_ASKPASS`/`SSH_ASKPASS`) natively inside the GUI via a socket tool bridge.
4. **Safety & transparency:** Read-only polling never snapshots or locks the working copy; untrusted repository configs trigger an explicit trust gate before running `jj`; destructive writes serialize cleanly and surface verbatim CLI invocations in a live Command Log.
5. **Cross-platform native binaries:** Single-binary desktop distribution (`CGO_ENABLED=0`) for macOS, Linux, and Windows from M0 CI.

### Non-Goals for v1.0 (Deferred to v1.1+)
- Sub-hunk line-range partial revert helper in Hunk Picker (v1.0 uses file tri-state checkboxes + hunk `Revert` + direct `Editable: true` buffer editing).
- Custom `List`/`Table`-based Annotate (`jj file annotate`) view.
- Custom single-key shortcut rebinding widget (`ui.ShortcutRecorder` rejects unmodified/Shift-only keys in MyGo `v1.0.0-beta.7`).
- Spanish (`es`) localization (v1.0 ships English-only strings; `mygo.json` omits `i18n` until v1.1).
- Signed delta auto-updater (`mygo.Updater`) and bundled `jj` binaries (v1.0 detects `jj` on login-shell `PATH` or user path setting, with manual/SHA-256 verified helper deferred to M5/v1.1 polish decision).
- Embedded terminal (`plugins/terminal`), Gerrit (`jj gerrit`), GitHub PR review views, `jj sparse` management, multi-workspace creation/deletion, mobile (`iOS`/`Android`), and `js/wasm` web targets.

### Anti-Goals
- Never mutate `~/.config/jj/` or repository `.jj`/`.git` config files.
- Never silently execute hooks, formatters, external diff tools, SSH wrappers, or filesystems monitors declared inside an untrusted repository.
- Never leak askpass credentials to stdout/stderr, the Command Log, or `crash.log`.
- Never allow UI signal untracked reads (`tt.Untracked()` must remain empty) or block the main thread on `jj` subprocesses.
- Never corrupt OS symlinks, executable bits, CRLF line endings, or binary files through text buffers.

---

## 3. Global Constraints

- **Go toolchain:** `go 1.27.3` minimum (`CGO_ENABLED=0` for all desktop builds and tests).
- **MyGo dependency:** Pin exact `github.com/egoist/mygo v1.0.0-beta.7` and `tool github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.7` in `go.mod` (never `@latest`, which resolves to `v0.11.1`).
- **Module & App metadata:** Go module `github.com/M1n-74316D65/jj-cliente`; `mygo.json` at repo root with `name: "jj-cliente"`, `slug: "jj-cliente"`, `identifier: "io.github.m1n74316d65.jjcliente"`, `license: "Apache-2.0"`, `main: "./cmd/jj-cliente"`, `out: "build"`.
- **Minimum `jj`:** Strict `0.48.0+` semver floor checked at startup.
- **Platform floors:** macOS (Metal), Windows 10 1803+ `amd64`/`arm64` (D3D11), Linux with `GTK >= 4.14` (Vulkan + automatic Cairo CPU fallback).
- **Release binary budget:** `< 20 MB` per desktop OS built with `-trimpath -s -w -tags mygo_noinspector`.
- **Zero-MyGo core boundary:** `internal/jj`, `internal/graph`, and `internal/bridge` MUST NEVER import `github.com/egoist/mygo` (or any subpackage under it).
- **Testing & UI invariants:** Unmodified shortcuts must never register via window-global `ui.Shortcut(0, ...)` (use container/list `OnKey` checking `!c.FocusTakesText()`); UI keyboard tests must use `tt.Key`; `len(tt.Untracked()) == 0` in every `ui.NewTester` test.

---

## 4. Approaches Considered

| Approach | Summary | Trade-offs | Decision |
|---|---|---|---|
| **A. MyGo Native UI (`package ui`) + `jj` CLI templates + GUI-as-tool bridge** | Pure Go signals UI drawn on GPU; reads via `--ignore-working-copy` & `StdoutPipe`; interactive ops via local socket + `diff-dump` stdout stream. | Zero cgo/JS build pain, ~12–14 MB binaries, native `DiffView`/`List`/`Painter` included; couples to MyGo beta churn unless UI is isolated behind `internal/views`. | **Chosen** — Fast native UX with strict package isolation (`internal/{jj,graph,bridge}` free of MyGo). |
| **B. MyGo Webview + TypeScript/React/Svelte** | Go backend over typed TS IPC + web DOM/diff UI. | Requires Bun/Vite dev workflow, WebKitGTK 6.0 / WebView2 runtime variance, heavier RAM/bundle, and leaves `ui/editor` + `ui.Painter` unused. | Rejected — Webview adds browser runtime & IPC complexity unnecessary given MyGo 1.0's native `DiffView` & `Painter`. |
| **C. Rust (`jj-lib` + Tauri/GPUI)** | Direct `jj-lib` crate access without CLI parsing. | Requires reimplementing `jj`'s three-write protocol (snapshot, transaction, WC/Git sync), suffers monthly Rust API churn in `jj-lib`, loses Go + MyGo pure-Go portability. | Rejected — Project goal targets Go + MyGo; `jj.Runner` interface leaves a clean swap boundary if `jj api` RPC lands later. |

---

## 5. Approved Technical Architecture

### 5.1 Package Boundaries & Layout
```text
jj-cliente/
  cmd/jj-cliente/           # GUI entrypoint; strips leaked JJ_CLIENTE_* on start; dispatches --jj-tool
  cmd/jj-cliente-askpass/   # Dedicated GIT_ASKPASS / SSH_ASKPASS companion binary/symlink
  internal/jj/              # ZERO MyGo: Runner, Semver gate, TOML serializer, workspace/trust scanner, templates, parsers, errors, conflict parser
  internal/graph/           # ZERO MyGo: parses \x1f 2D graph spans into structured lanes & edges
  internal/bridge/          # ZERO MyGo: token-authenticated multiplexed socket server/client + diff-dump stdout mode
  internal/repo/            # Service: write queue, LRU FilePatch cache, resolved watchers (op_heads, .git, workspace)
  internal/app/             # Main-thread signals/stores, login-shell PATH resolver, actions, change-keyed draft buffers
  internal/views/           # MyGo ui components (log, details, diff, hunkpicker, merge, oplog, bookmarks, dialogs, settings)
  internal/theme/           # Graph lane palette & semantic badge styling
  internal/fakejj/          # Scriptable in-memory Runner (Result{Stdout, Stderr}, Stream) for fast tests
  e2e/                      # Real-jj integration suite across Linux, macOS, Windows
```

### 5.2 `jj.Runner`, Trust Gate, & Process Isolation
- **Untrusted Repository Gate (`internal/jj/trust.go`):** Before spawning *any* `jj` subprocess on a workspace (even `--ignore-working-copy log`, which auto-migrates `.jj/repo/config.toml` into `~/.config/jj/repos/<hash>/config.toml`), inspect `<ws>/.jj/repo/config.toml`, `<ws>/.git/config`, and existing user repo config files directly in Go for unsafe override keys (`fsmonitor.backend`, `ui.diff-formatter`, `ui.pager`, `git.executable-path`, `merge-tools.*`, `ui.editor`, `signing.*`, `fix.tools.*`, `core.sshCommand`, `core.fsmonitor`, `credential.helper`, `remote.*.uploadpack`, `include.*`). Wait for explicit user confirmation before executing `jj`.
- **Uniform invocation & TOML quoting (`toml.go`, `runner.go`):** Every command includes `--color=never --no-pager -R <wsRoot>` plus forced per-invocation safety overrides (`ui.log-word-wrap=false`, `ui.paginate=never`, `ui.graph.style=curved`, `fsmonitor.backend=none`, `ui.diff-formatter=:git`, `git.executable-path=<resolved-git>`), serialized strictly as TOML basic strings/arrays (avoiding `json.Marshal`'s `\u003c` quirks and handling Windows backslashes across **all** keys including `ui.editor`).
- **Reads vs writes vs streaming:** `Read` adds `--ignore-working-copy`. `Write` omits it unless `--at-op` preview mode is active, in which case `Write` rejects calls locally because `jj --at-op` permits mutations. Every call returns `Result{Stdout, Stderr}` so callers capture `exit 0` warnings (`git push --dry-run`, `jj util snapshot` `>1 MiB` skip warnings, `Concurrent modification detected`, bookmark conflict hints). `Stream` reads NDJSON incrementally via `StdoutPipe` with context cancellation.
- **Process groups & Windows console hiding:** Unix uses `Setpgid: true` and terminates `-pgid` (`SIGTERM` grace then `SIGKILL`) on cancel/timeout so hung `git`/`ssh` grandchildren die cleanly; Windows uses Job Objects (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) and `SysProcAttr{HideWindow: true}` on non-interactive `Runner` processes to stop `-H=windowsgui` console flashes.
- **Verified `0.48.0` Error Mapping (`errors.go`):** Maps exact stderr strings (`working copy is stale`, `is immutable` w/ hard `root()` disable, `doesn't exist`, `didn't resolve to any revisions`, `Failed to parse revset`, `resolved to more than one revision`, `is divergent`, `No revisions to describe.`, `Concurrent modification detected`, `since it has no description`, `Stopped due to error after resolving`, `output file is either unchanged or empty`).

### 5.3 Templates, Schemas, & Graph Topology
- **Log template:** Retains `\x1f` prefix so `jj` draws exact curved edges even on elided revsets (`mine()`, `bookmarks()`, `@ | root()`), since `parents` omits elided ancestors and `Commit` lacks `visible_parents()`. `internal/graph` parses `Graph`/`Below` 2D spans into `{NodeLane, NodeKind, Edges[]}` (rendering via `ui.Painter` + `ui.Path`), validated by golden parity against `jj`.
- **Schema fixes:** Rows key by `commit_id`; `change_offset` renders `/0`/`/1` on divergent changes; `working_copies` projects `working_copies.map(|w| w.name())`; bookmark targets decode as `[]*string` (preserving `null` in add/delete conflicts) with guarded `tracking_ahead_count`; colocated `git` pseudo-remote is filtered from badges by default; details use lazy `if(signature, ...)`; `op log` uses `--no-graph` decoding `username`/`hostname` (no `user`/`tags`); `evolog` uses `--no-graph` + `inter_diff().git()`.

### 5.4 Workspace Resolution, Watchers, & Cache (`repo.Service`)
- **Workspace pointer (`workspace.go`):** Stat `<ws>/.jj/repo`; if a regular file (secondary workspace), resolve its relative path from `<ws>/.jj` to find `op_heads/heads/`.
- **Colocated `.git` detection:** Locate `.git` (dir or worktree file); watch `.git/HEAD`, `.git/refs/`, and `.git/packed-refs` (never `.git/objects/`) to trigger debounced `jj git import` / `jj util snapshot` on external `git` commands.
- **Bounded workspace watching:** Pass full `.jj`/`.git`/nested `.gitignore`/`.jjignore` + vendor dir pruning into `FileWatchOptions.Ignore`, raise `MaxEntries` above `8192`, handle `ErrWatchLimit`/`ENOSPC` cleanly without combining `HintsOnly` + `Poll` (`watch.go:200` rejects both together), coalesce build storms, and suppress auto-snapshots while `ErrStale` is active or a bridge modal holds the write queue.
- **Cache:** Key reads by `(opID, atOp, userConfigMtime, gitHead, query)` and store LRU-bounded `FilePatch`/diff bytes rather than retained `DiffState` widget trees.

### 5.5 Split Tool Bridge & Askpass (`internal/bridge`, `cmd/jj-cliente-askpass`)
- **Channel 1 — Non-interactive `--jj-tool diff-dump`:** `jj diff --tool jj-cliente` passes relative `left`/`right` with `PWD=/tmp/jj-diff-*` and forwards tool stdout to `jj diff`'s stdout. `diff-dump` resolves `filepath.Abs`, reads `$left`/`$right` safely via `os.Lstat` inside the subprocess before temp dirs vanish, and writes framed bytes straight to stdout (no socket lock, safe for concurrent reads).
- **Channel 2 — Interactive multiplexed socket (`diffedit`, `merge`, `editor`, `askpass`):**
  - Short `< 100`-byte private `0700` `AF_UNIX` path (Windows DACLs + loopback/token fallback verified in M0 CI).
  - Every request carries `RequestID` + CSPRNG `JJ_CLIENTE_TOKEN`; Unix connections verify peer UID (`SO_PEERCRED`/`LOCAL_PEERCRED`).
  - `handle(req)` selects on `cmdCtx.Done()` and window close so closing/cancelling returns `{OK: false}` immediately, tears down the modal, kills `jj`'s process group, and unblocks the write queue.
- **Askpass (`cmd/jj-cliente-askpass`):** Dedicated companion binary invoked via `GIT_ASKPASS`/`SSH_ASKPASS` (with `SSH_ASKPASS_REQUIRE=force`, dummy `DISPLAY=:0` when unset on Unix, `GIT_TERMINAL_PROMPT=0`) **only** on remote commands — never via fragile `argv[1]` heuristics. GUI clears leaked `JJ_CLIENTE_*` env on startup; askpass secrets bypass logs/crash dumps, zero buffers, and evict keychain/memory cache entries on auth failure (with graceful session fallback if `mygo.Secrets` returns `ErrUnsupported`).

### 5.6 UX & Interactive Tool Contracts
- **Shortcuts & DnD:** Single-key actions (`N`, `S`, `/`, `Backspace`) attach to `revList.OnKey` checking `!c.FocusTakesText()`; `Enter` uses `List.OnActivate`; macOS supports `⌥⌘N`/`⌥⌘P` alongside `F7`; description edits use `⌘S` (`ui.TextArea`, `describe --stdin`) separated from `⌘↵` (`commit -m` on `@`), preserving unsaved drafts keyed by `change_id` across snapshot refreshes. Rebase DnD uses row drag handles + `OnDragMove`/`OnDrop` + `c.Modifiers()` + `.DragLabel` + floating preview badge clarifying `-s` (default) vs `-r` vs `-b` and newest-first `-A` (top) vs `-B` (bottom), alongside keyboard dialog `R`.
- **Hunk Picker & Merge Editor:** Hunk Picker inspects `os.Lstat` (keeping binaries, symlinks via `os.Readlink`/`os.Symlink`, and `0755` exec bits as whole-file `ui.CheckboxState` entries) and loads full text files into `DiffState{Old, New, Editable: true}` with custom `RenderHunkActions` (removing mutating `Keep`) saved via `Buffer.WriteTo` (preserving CRLF). Multi-section `split` editor files (`JJ: describe <hex> -------`) are parsed when `-m` is omitted. Merge Editor invokes `jj resolve` one file at a time (or checkpoints pre-resolve `opID` on multi-file batches), routes 3+ side conflicts to `jj resolve --tool :editor`, parses all 4 `diff` markers (`<<<<<<<`, `%%%%%%%`, `\\\\\\\`, `+++++++`, `>>>>>>>`) + `snapshot` + `git` + dynamic marker lengths, renders via `editor.View(st)` (`mount.go:28`) w/ `LineBackgrounds` + `SetBlocks`, and blocks unchanged exit-`0` Apply.
- **Login-shell `PATH` discovery (`internal/app/path.go`):** Resolves Homebrew/Cargo/Nix user `PATH` in M0/M1 (critical on macOS Finder launches) and forwards it to `jj` so `jj` locates `git`, `ssh`, and `gpg`.

---

## 6. Subsystem Roadmap (Per-Milestone Plan Boundaries)

Because M0–M5 span multiple distinct subsystems, each milestone receives its own `writing-plans` implementation plan built sequentially on tested interfaces:

| Milestone | Scope Summary | Option B Estimate |
|---|---|---|
| **M0: Foundations** | Module, `mygo.json`, Apache-2.0 docs, `internal/jj` core (`toml`, `version`, `workspace`, `trust`, `runner` w/ PG kill & `HideWindow`, `templates`/`parsers`), `internal/bridge` (`RequestID`+token+`diff-dump`), `fakejj`, login-shell `PATH`, CLI/askpass stubs, real-`jj` e2e, & 3-OS CI | **1–1.5 wk** |
| **M1: Read-only viewer** | Trust gate UI, Start Screen & single-instance multi-window lifecycle, streaming NDJSON `ui.List`, `internal/graph` (`\x1f` → `ui.Painter`), `DiffView` details w/ binary/non-UTF-8/symlink guards, resolved watchers & LRU cache, Command Log, focus-scoped shortcuts | **2.5–3.5 wk** |
| **M2: Core editing** | Serialized write queue, Undo/Redo, `⌘S`/`⌘↵` draft-safe describe/commit, repeated `-r` mutations, `root()`/immutable guards, Divergence Triage, bookmark conflict picker, custom DnD overlay, snapshot coalescing | **2.5–3 wk** |
| **M3: Interactive tools** | Multiplexed bridge modal lifecycle, `--jj-tool diff-dump` merge diffs, Hunk Picker (`Editable: true`, `Lstat`, `WriteTo`), multi-section `split` editor, 2-way & 3+-side `:editor` Merge Editor (`conflicts.go`, `editor.View` + `SetBlocks`) | **2.5–3 wk** |
| **M4: Remotes & history** | Fetch/push streaming progress, `--dry-run` stderr preview, behind-bookmark move prompt, full `jj-cliente-askpass` UI & keychain fallback, Op Log `--at-op` read-only time travel, Evolog `interdiff`, Clone/Init | **2–2.5 wk** |
| **M5: Polish & ship** | Theme/accessibility pass, settings (`ShortcutRecorder` modified keys), 50k tuning, 3-OS native CI installers (`.dmg`/notarize, NSIS, `.deb`/`.rpm`), docs, opt-in crash upload (`crash.go`), `jj` missing-binary guide/download | **1.5–2 wk** |
| **Total (Option B Trimmed)** | Full everyday GUI (Option A full scope adds ~5–9 wk for line-range hunk revert, Annotate, single-key rebinding, `es` i18n, & delta auto-updates) | **12–15 wk** |

---

## 7. What Is Left to the Builder

- Exact internal unexported types, file helper splits, and test fixture repo commit graphs inside each package, provided public `Consumes`/`Produces` interfaces and package boundaries (`internal/{jj,graph,bridge}` free of MyGo) are preserved.
- Exact `style.Of(...)` visual styling choices, palette shades following `s.Palette` (`internal/theme`), and log badge layout details consistent with `ui.List` fixed `RowHeight` and `RowLabel` accessibility requirements.
