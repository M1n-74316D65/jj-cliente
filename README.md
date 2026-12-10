# jj-cliente

A fast, native, multi-window desktop GUI for [Jujutsu (`jj`)](https://github.com/jj-vcs/jj) written in pure Go (`CGO_ENABLED=0`) using [MyGo](https://github.com/egoist/mygo).

Read the full user manual in [**English (`docs/usage.md`)**](docs/usage.md) or [**Español (`docs/usage.es.md`)**](docs/usage.es.md).

## Screenshots

### Workspace (Graph Log, Details & Diff)
![Workspace showing multi-lane graph log, bookmarks, details, and diff viewer](docs/screenshots/workspace.png)

### Start Screen & Verified `jj` Downloader
![Start Screen with Open, Clone, Initialize, and verified jj downloader](docs/screenshots/start.png)

### Settings & Keymap Editor
![Settings window with jj path, theme, language, diff defaults, and keymap editor](docs/screenshots/settings.png)

## Features

- **Pure Go UI & Native Rendering:** Zero CGo runtime dependencies across Linux (GTK 4), macOS (Metal), and Windows (D3D11), with sub-20 MiB stripped release binaries.
- **Faithful Jujutsu Workflows:** Serialized per-repo write queue with `--at-op` stale-action guards, live filesystem auto-snapshotting, full 2D curved commit graph tested at 50,000+ commits, customizable revset filter presets, and literal CLI Command Log drawer.
- **Core Revision Editing:** Inline Describe (`⌘S`) & Commit (`⌘↵`) with per-`change_id` draft recovery, New/Edit/Abandon/Duplicate/Revert/Restore/Parallelize/Simplify-parents/Squash, multi-select Drag-and-Drop & modal Rebase, Divergence triage, Bookmarks panel (`??` conflict resolution), and one-click Undo/Redo (`⌘Z` / `⇧⌘Z`).
- **Interactive IPC Bridge (`--jj-tool`):** Built-in Hunk Picker (`jj split`, `squash -i`, `restore -i`, `diffedit`, and sub-hunk line range revert), multi-section `ui.editor`, and conflict Merge Editor (`jj resolve`).
- **Remotes & History:** Git Fetch & Push with `--dry-run`, streaming progress, and `jj-cliente-askpass` modal (OS keyring + redacted logs); Operation Log (`--at-op` read-only time travel, `op restore`/`revert`), Evolog (`inter_diff().git()`), and virtualized Annotate.
- **Polish, Localization & Packaging:** WCAG AA light/dark themes, keyboard & screen-reader accessibility, live `en`/`es` i18n, Settings & single-key/global Keymap editor, signed delta auto-updater (`internal/updater`, disabled in unsigned builds), HTTPS + SHA-256 runtime `jj` downloader (`internal/jjdl`), and opt-in crash reporting.

## Prerequisites & Installation

- **Operating systems:**
  - **Linux:** GTK >= 4.14 (Vulkan with automatic Cairo CPU fallback)
  - **macOS:** 12.0+ (Metal)
  - **Windows:** Windows 10 1803+ (`amd64` / `arm64`, D3D11)
- **Jujutsu (`jj >= 0.48.0`):** If `jj` is not already installed on your `PATH`, the Start Screen offers **Download jj 0.48.0…** (`internal/jjdl`), which downloads the official release archive over HTTPS, verifies its pinned SHA-256 digest, clears `com.apple.quarantine` on macOS, and places the Apache-2.0 `NOTICE` beside the binary. *(Upstream `jj-vcs/jj` v0.48.0 does not publish standalone Sigstore bundle files, so verification relies on pinned SHA-256 over HTTPS.)*

## Security & Privacy

- **Zero Telemetry / Opt-In Crash Reports:** Nothing is ever transmitted automatically. Unhandled crashes write a secret-redacted `crash.log` locally (`0600`) and offer a browser-pre-filled **Open GitHub Issue** link only upon explicit click.
- **Repository Trust Gate:** Static inspection of repo-local `.jj/repo/config.toml` hooks/tool overrides prompts before running `jj` in an untrusted workspace.
- **Safe Secret Redaction:** Askpass credentials and URL userinfo are scrubbed from stdout/stderr, Command Log, and crash reports.

## Architecture

Core Jujutsu, graph, conflict, downloader, and IPC packages remain pure Go with zero MyGo UI dependencies (enforced cross-platform by `TestZeroMyGoBoundary` in [`internal/jj/boundary_test.go`](internal/jj/boundary_test.go)):

- `internal/jj` — `jj` CLI runner, `>= 0.48.0` semver gate, strict TOML config serialization, workspace/git resolution, static trust scanner, NDJSON templates/parsers, and error classifiers
- `internal/graph` — `\x1f`-delimited 2D log graph lane & edge layout engine (`IncrementalParser` + batch parser)
- `internal/conflicts` — Pure Go conflict marker parser, renderer, and sub-hunk line-range revert helper
- `internal/bridge` — Token-authenticated local socket IPC bridge and `diff-dump` tree helper
- `internal/jjdl` — HTTPS-only, pinned SHA-256 runtime downloader for official `jj` releases

## Development

Requires **Go 1.27.3+** (`CGO_ENABLED=0`) and `jj >= 0.48.0`:

```bash
# Format, vet across target OSes, MyGo static checks, i18n check, and tests
gofmt -w .
for os in linux darwin windows; do CGO_ENABLED=0 GOOS=$os go vet ./...; done
for d in $(go list -f '{{.Dir}}' ./...); do go tool mygo vet "$d"; done
go tool mygo i18n check
CI=true CGO_ENABLED=0 go test -count=1 ./...
CI=true go test -race -count=1 ./internal/... ./e2e/...

# Stripped release binary (< 20 MiB)
CGO_ENABLED=0 go build -trimpath -tags mygo_noinspector -ldflags="-s -w" -o build/jj-cliente ./cmd/jj-cliente
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o build/jj-cliente-askpass ./cmd/jj-cliente-askpass
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for boundary and safety rules.

## License

Apache-2.0 — see [LICENSE](LICENSE).
