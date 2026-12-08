# jj-cliente

A fast, native desktop GUI for [Jujutsu (`jj`)](https://github.com/jj-vcs/jj) written in pure Go using [MyGo](https://github.com/egoist/mygo).

## Prerequisites

- **Go:** `1.27.3+` (`CGO_ENABLED=0`)
- **Jujutsu:** `jj >= 0.48.0` on `PATH`
- **Desktop platforms:**
  - **Linux:** `GTK >= 4.14` (Vulkan with automatic Cairo CPU fallback)
  - **macOS:** Metal
  - **Windows:** Windows 10 1803+ (`amd64` / `arm64`, D3D11)

## Architecture

Core Jujutsu and IPC packages remain pure Go with zero MyGo dependencies (enforced by `TestZeroMyGoBoundary` in `internal/jj/boundary_test.go`):

- `internal/jj` — `jj` CLI runner, `>= 0.48.0` semver gate, strict TOML config serialization, workspace & colocated `.git` resolution, untrusted repo scanner, templates, parsers, and error classifiers
- `internal/graph` — `\x1f`-delimited 2D log graph span parser
- `internal/bridge` — token-authenticated interactive tool socket bridge and non-interactive `diff-dump` mode

## Development

```bash
CGO_ENABLED=0 go test -v ./...
go vet ./...
go tool mygo version
```

## License

Apache-2.0 — see [LICENSE](LICENSE).
