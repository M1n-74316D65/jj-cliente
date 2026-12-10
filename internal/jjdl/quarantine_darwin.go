//go:build darwin

package jjdl

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

func clearQuarantine(ctx context.Context, path string) error {
	cmd := exec.CommandContext(ctx, "xattr", "-d", "com.apple.quarantine", path)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	lower := strings.ToLower(string(bytes.TrimSpace(out)))
	if strings.Contains(lower, "no such xattr") {
		return nil
	}
	return fmt.Errorf("jjdl: clear com.apple.quarantine on %s: %w (%s)", path, err, strings.TrimSpace(string(out)))
}
