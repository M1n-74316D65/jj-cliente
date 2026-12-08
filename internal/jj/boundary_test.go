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
	out, err := exec.Command("go", append([]string{"list", "-test", "-f", `{{.ImportPath}} {{join .Deps " "}}`}, pkgs...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("go list failed: %v\n%s", err, out)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if strings.Contains(line, "github.com/egoist/mygo") {
			t.Fatalf("MyGo dependency forbidden in core packages: %s", line)
		}
	}
}
