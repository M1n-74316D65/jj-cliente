# jj-cliente User Guide

`jj-cliente` is a native desktop client for [Jujutsu (`jj`)](https://github.com/jj-vcs/jj) written in pure Go (`CGO_ENABLED=0`) on top of [MyGo](https://github.com/egoist/mygo).

All repository operations run through the official `jj` CLI (`>= 0.48.0`) with deterministic machine-readable templates, explicit revision/operation guards, and zero unprompted mutations to your global `~/.jjconfig.toml` or repository config files.

---

## 1. Start Screen & Repository Security Gate

When launched without a workspace path argument, `jj-cliente` opens the **Start Screen**:

- **Status pill (`jj 0.48.0` / `jj not found`)**: Verifies the configured or discovered `jj` executable (`>= 0.48.0`) at startup without relying solely on minimal GUI bundle `PATH`.
- **Verified Runtime `jj` Downloader**: When no compatible `jj` binary is found on your system, an inline banner offers **Download jj 0.48.0…** to fetch the official release archive over HTTPS, verify its pinned SHA-256 checksum, safely extract the binary, clear macOS Gatekeeper quarantine (`com.apple.quarantine`), copy the Apache-2.0 `NOTICE` beside the binary, and save its path in preferences.
- **Open Repository…**: Pick an existing workspace via the native folder chooser or enter a local path directly.
- **Clone Repository…**: Runs `jj git clone` with `--colocate` enabled by default, streaming stderr progress, credential prompts (`jj-cliente-askpass`), and cancel support.
- **Initialize Repository…**: Runs `jj git init` on an existing or new directory; automatically detects an existing `.git` folder and defaults to `--colocate`.
- **Recent Repositories**: Lists previously opened workspaces (up to 20, in MRU order) with one-click reopen or removal.
- **Settings**: Opens the standalone Settings window directly from the Start Screen.

### Repository Trust Gate

Before running any `jj` command inside a workspace (including via CLI argument, Recent Repositories, or dragging onto the window), `jj-cliente` statically parses `.jj/repo/config.toml` (and workspace-local config) in pure Go. If external tool overrides or command hooks are detected (such as custom diff/merge/editor tools, signing commands, or fsmonitor commands), a **Trust repository?** modal displays every override and its source before `jj` is ever executed.

---

## 2. Workspace Layout

Each open repository opens in its own independent window and serialized write queue:

- **Top Toolbar**: Workspace name + optional badges (`secondary workspace`, `colocated git`), refresh indicator, `Fetch`, `Push`, `Undo`, `Redo`, `Op Log`, `Command Log`, `Palette`, `Open…`, and `Settings`.
- **Banners**:
  - **Stale Working Copy** (`Update stale`): Surfaces when the working copy fell behind another workspace or external op.
  - **Read-Only `--at-op` Preview** (`Return to present`): Shown while inspecting historical operations.
  - **Watcher / Snapshot Warnings**: Alerts if file watching falls back to manual refresh or if automatic snapshotting was refused (>1 MiB untracked threshold / error).
  - **Auto-Updater Banner** *(only when release signing keys are compiled in)*: Notifies of signed updates with one-click install & relaunch.
- **Left Pane**:
  - **Log Tab**: Filter bar with customizable quick-select revset chips (`default`, `::@`, `mine()`, `conflicts()`, `bookmarks()`, `trunk()..@`, `all()`), tip callout for `description(substring:"...")`, curved multi-lane commit graph, badges (`@` working copy, `conflict`, `inherited conflict`, `divergent`, `immutable`, `root`, `hidden`), bookmarks, tags, and virtualized scrolling tested at 50,000+ commits.
  - **Bookmarks Tab**: Create, set, move, rename, delete, forget, track, and untrack local/remote bookmarks; resolve conflicted bookmark targets (`name??`); toggle colocated `@git` bookmarks.
- **Right Pane (Tabs)**:
  - **Changes**: Revision header metadata, parent links, inline **Describe / Commit** editor, changed-file list with status pills, conflict resolution actions (`Resolve file`, `Resolve all`), and syntax-highlighted **Unified / Split Diff Viewer**. Large (>1 MiB), binary/non-UTF-8, symlink (`120000`), mode-only, and empty changes show safe pre-flight cards instead of freezing the UI.
  - **Evolog**: Revision evolution timeline with commit predecessor counts and step-by-step `inter_diff().git()` patches.
  - **Annotate**: Virtualized line-by-line blame view showing short change ID, author, relative age, line number, and source line; click any change ID to jump to that revision in the log. Safely guards binary, symlink, and deleted files.

---

## 3. Core Editing & History Navigation

All mutations run through a per-repository **Write Queue** stamped with `--at-op` guards so stale UI actions cannot race external workspace edits:

- **Inline Describe (`⌘S`) & Commit (`⌘↵`)**: Edits the description of any mutable revision (or `jj commit` on `@`). Unsaved drafts are preserved in memory per `change_id`. If the description changes externally in the background, a **Use Theirs / Keep Mine** banner prevents silent overwrites. UTF-8 and CRLF descriptions are passed verbatim via `--stdin`.
- **Revision Actions (Context Menu, Single-Key Shortcuts & Palette)**:
  - `New child`, `New merge` (select 2+ rows), `New after`, `New before`
  - `Edit` (immutable commits offer creating a child `jj new` instead)
  - `Abandon` (multi-select supported with confirmation + one-click Undo)
  - `Duplicate`, `Revert`, `Restore from parent…`, `Parallelize`, `Simplify parents`, `Squash into parent`
  - `Compare with @` (`jj interdiff --git`), `Show Ancestors` (`::rev`)
- **Rebase Dialog (`⇧R`)**: Choose source scope (`-r` revision, `-s` with descendants, `-b` branch), destination placement (`-o` onto, `-A` after, `-B` before), optional `--skip-emptied`, and a live `CountRevset` preview ("Will move N revision(s)") before running.
- **Drag-and-Drop**: Drag single or multi-selected revisions onto another row (`Before`, `Onto`, `After`, or hold **Shift** / modifier to squash into target), or drag a bookmark pill onto a log row to move it.
- **Divergence Triage Modal**: Inspect divergent copies side-by-side with live interdiff, **Converge** (`jj rebase` / squash helpers), **Abandon Copy**, or **Keep Both**.
- **Undo / Redo & Toast Stack**: `⌘Z` / `⇧⌘Z` run `jj undo` / `jj redo`; mutation toasts include a one-click **Undo** action for reversible writes.
- **Command Log Drawer (`⌘L`)**: Displays every exact literal CLI invocation, duration, and status for learning `jj` or debugging workflows.

---

## 4. Interactive Tools (IPC Bridge)

`jj-cliente` exposes an authenticated local socket bridge (`--jj-tool`) so interactive `jj` workflows run cleanly inside native modal editors with full cancellation support on dialog/window close:

- **Hunk Picker** (`Split…`, `Squash interactively…`, `Restore interactively…`, `Diff edit…`):
  - Parses left/right snapshot trees safely (preserving CRLF line endings, file modes `+x`, symlinks, and binary guards via `os.Lstat`).
  - Toggle individual files, hunks, or revert selected line ranges within a hunk before committing changes back to `$output`.
- **Multi-Section Message Editor (`ui.editor`)**:
  - Opens when `jj` launches an editor for single messages or multi-commit `JJ: describe <hex>` sections (such as `jj split`), showing dimmed `JJ:` metadata comments and dedicated tabs per section.
- **Conflict Merge Editor (`Resolve conflicts…`)**:
  - Dedicated 2-way conflict marker parser (`internal/conflicts`) highlighting conflict regions with `LineBackgrounds`, per-hunk actions (**Take A**, **Take B**, **Take both**, **Base**, **Edit**), and `⌘[` / `⌘]` conflict stepping.
  - Guards against accidentally saving unresolved conflict markers unless explicitly allowed.
  - For 3+ sided conflicts in `jj resolve`, opens an interactive marker/editor flow automatically.

---

## 5. Git Remotes, Authentication & Operation Log

- **Git Fetch & Push (`Fetch` / `Push` buttons or Palette)**:
  - Filter remotes, toggle `--all-remotes` or `--tracked`, or filter specific branches (`-b`).
  - **Push** always supports **Preview Push (`--dry-run`)** and surfaces smart recovery actions on rejection (move bookmark to `@`, `Fetch first`, `--allow-empty-description`, `--allow-private`, `--allow-conflicts`).
  - Streams live remote progress (handling `\r` updates and `\n` lines).
- **Askpass Credentials (`jj-cliente-askpass`)**:
  - Handles HTTP(S) username/password/token prompts and SSH host-key confirmation (`yes` / `no`) in a native modal.
  - Canceling cancels the active process group immediately.
  - Optional **Remember in system keychain** (`mygo.Secrets`, with in-memory fallback when no keychain daemon is active). All secrets and URL userinfo credentials are automatically redacted from stderr, Command Log, and crash logs.
- **Operation Log (`⌘⇧O`)**:
  - Browse recent repository operations, compare consecutive ops (`op show`, `op diff -p`), click any op to enter **Read-Only `--at-op` Time-Travel Mode**, or execute **Restore to this op…** (`jj op restore`) / **Revert this op…** (`jj op revert`) with confirmation and Undo support.

---

## 6. Settings & Default Keymap

Open **Settings** with `⌘,` (macOS) / `Ctrl+,` (Windows/Linux) or the toolbar **Settings** button:

- **General**: Override or browse for `jj` binary path (`Validate` / `Auto`), switch Theme (`System` / `Light` / `Dark`), switch Language (`English` / `Español` live across all open windows), toggle `Auto-snapshot working copy on file changes`.
- **Diff**: Set default Diff Layout (`Unified` / `Split`) and Context Lines (`0–20`, default `3`).
- **Revset Presets**: Add, remove, or reset quick-select filter chips.
- **Keyboard Shortcuts**: Record modified global shortcuts, rebind single-key (or `Shift+key`) log actions, detect duplicate binding conflicts per scope, and **Restore Defaults**.

> Note: Navigation and dialog control keys (`↑`, `↓`, `←`, `→`, `Enter`, `Space`, `Escape`, `Tab`, `Backspace`, `Delete`, `Home`, `End`, `PageUp`, `PageDown`) are reserved and cannot be rebound. On Linux and Windows, `⌘` corresponds to `Ctrl`.

### Global Window Shortcuts (`ScopeGlobal`)

| Action | Default (`macOS` / `Linux & Windows`) | Palette / Scope |
| --- | --- | --- |
| Command Palette | `⌘K` / `Ctrl+K` | Global |
| Save Description | `⌘S` / `Ctrl+S` | Global |
| Commit Working Copy (`@`) | `⌘↵` / `Ctrl+Enter` | Global |
| Undo Operation | `⌘Z` / `Ctrl+Z` | Global |
| Redo Operation | `⇧⌘Z` / `Ctrl+Shift+Z` | Global |
| Focus Revset Input | `⌘F` / `Ctrl+F` | Global |
| Refresh Repository | `⌘R` / `Ctrl+R` | Global |
| Toggle Operation Log | `⇧⌘O` / `Ctrl+Shift+O` | Global |
| Toggle Command Log | `⌘L` / `Ctrl+L` | Global |
| Toggle Unified / Split Diff | `⇧⌘D` / `Ctrl+Shift+D` | Global |
| Git Fetch | *Unbound* *(bindable in Settings)* | Global |
| Git Push | *Unbound* *(bindable in Settings)* | Global |
| Open Repository | `⌘O` / `Ctrl+O` | Global |
| Open Settings | `⌘,` / `Ctrl+,` | Global |

### Revision List Single-Key Bindings (`ScopeLogList`)

Active whenever the revision list has focus (and no modal or text input is focused):

| Action | Default Key | Command Equivalent |
| --- | --- | --- |
| Move Selection Down | `J` | Next row |
| Move Selection Up | `K` | Previous row |
| Focus Revset Filter | `/` | Focus revset bar |
| Jump to Working Copy (`@`) | `G` | Select `@` row |
| New Child Revision | `N` | `jj new <selected>` |
| Edit Revision | `E` | `jj edit <selected>` |
| Squash into Parent | `S` | `jj squash -r <selected>` |
| Duplicate Revision | `D` | `jj duplicate <selected>` |
| Rebase Revision | `⇧R` | Open Rebase modal |
| Split Revision | `⇧S` | Interactive Hunk Picker `jj split` |
| Abandon Revision | `A` | Abandon confirmation dialog |
| Describe Revision | `C` | Focus inline description editor |
| Create / Move Bookmark | `B` | Open Bookmarks tab |
| Next Conflicted Revision | `]` | Cycle forward to next conflict |
| Previous Conflicted Revision | `[` | Cycle backward to previous conflict |
| Resolve Conflicts | `X` | Open Merge Editor (`jj resolve`) |

---

## 7. Runtime Verification, Auto-Updater & Crash Reporting

### Runtime `jj` Downloader Verification (`internal/jjdl`)

- Enforces **HTTPS-only** URLs across both the initial request and every HTTP redirect.
- Verifies every downloaded archive byte-for-byte against the **pinned SHA-256** digest in [`internal/jjdl/pins.go`](../internal/jjdl/pins.go) before extracting any files.
- Extracts archives in a sandboxed staging directory rejecting `..` path traversal, absolute paths, drive letters, and symlinks/hardlinks.
- Upstream `jj-vcs/jj` `v0.48.0` release assets do not ship standalone Sigstore attestation bundle files alongside `.tar.gz`/`.zip` archives, so download verification relies on pinned SHA-256 digests over HTTPS and documents the exact verified digest in the adjacent `NOTICE` file.

### Auto-Updater (`internal/updater`)

- Wraps `mygo.Updater` with Ed25519 signature + SHA-256 archive verification over HTTPS-only GitHub Release manifests (`update-<goos>-<goarch>.json`) and delta support.
- Throttles automatic startup checks to at most once every **24 hours** (`LastUpdateCheck`).
- Unsigned development/CI builds without embedded release public keys keep `mygo.Updater.Enabled() == false`, hiding update menu items and performing zero network update checks.

### Opt-in Crash Reporting (`internal/app/crash.go`, `internal/views/crashreport`)

- Unhandled panics or fatal startup errors write a redacted stack/error trace to the per-user `crash.log` (`0600` permissions, all registered tokens and URL credentials scrubbed).
- **Zero automatic telemetry:** nothing is ever sent in the background. On the next launch, an opt-in dialog offers:
  - **View** / **Hide**: Inspect the redacted crash log locally.
  - **Open GitHub Issue**: Opens a pre-filled, truncated, secret-redacted GitHub issue URL in your browser only when you explicitly click the button.
  - **Dismiss**: Deletes the pending `crash.log` file from disk.
