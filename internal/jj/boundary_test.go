package jj_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestZeroMyGoBoundary(t *testing.T) {
	pkgs := []string{
		"github.com/M1n-74316D65/jj-cliente/internal/jj",
		"github.com/M1n-74316D65/jj-cliente/internal/graph",
		"github.com/M1n-74316D65/jj-cliente/internal/bridge",
		"github.com/M1n-74316D65/jj-cliente/internal/conflicts",
		"github.com/M1n-74316D65/jj-cliente/internal/jjdl",
	}
	baseEnv := filterEnvKeys(os.Environ(), "GOOS", "CGO_ENABLED")
	for _, goos := range []string{"linux", "darwin", "windows"} {
		t.Run(goos, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), "go", append([]string{"list", "-test", "-f", `{{.ImportPath}} {{join .Deps " "}}`}, pkgs...)...)
			cmd.Env = append(append([]string(nil), baseEnv...), "GOOS="+goos, "CGO_ENABLED=0")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("go list (GOOS=%s) failed: %v\n%s", goos, err, out)
			}
			for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
				if strings.Contains(line, "github.com/egoist/mygo") {
					t.Fatalf("MyGo dependency forbidden in core packages (GOOS=%s): %s", goos, line)
				}
			}
		})
	}
}

func filterEnvKeys(env []string, drop ...string) []string {
	out := make([]string, 0, len(env))
	for _, entry := range env {
		key, _, hasEq := strings.Cut(entry, "=")
		if hasEq {
			skip := false
			for _, d := range drop {
				if strings.EqualFold(key, d) {
					skip = true
					break
				}
			}
			if skip {
				continue
			}
		}
		out = append(out, entry)
	}
	return out
}
