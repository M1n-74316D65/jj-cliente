# Contributing to jj-cliente

Thank you for contributing to `jj-cliente`!

## Toolchain & Dependencies

- **Go:** `1.27.3+` with `CGO_ENABLED=0` for desktop builds and tests.
- **Jujutsu:** `jj >= 0.48.0`.
- **MyGo:** Pinned to `github.com/egoist/mygo v1.0.0-beta.7` (do not upgrade to `@latest` without explicit review).

## Package Boundaries

- `internal/jj`, `internal/graph`, and `internal/bridge` **must never** import `github.com/egoist/mygo` (or any of its subpackages).
- This boundary is enforced automatically by `TestZeroMyGoBoundary` in `internal/jj/boundary_test.go`.

## Safety & Testing Guidelines

- Follow Red -> Green -> Refactor test-driven development for changes.
- Before submitting changes, verify:
  ```bash
  CGO_ENABLED=0 go test -v ./...
  go vet ./...
  ```
- Never mutate `~/.config/jj/` or repository `.jj`/`.git` config files; pass safety overrides per invocation.
- Never log askpass credentials or tokens to stdout, stderr, the Command Log, or `crash.log`.

## License

All contributions are licensed under the [Apache-2.0 License](LICENSE).
