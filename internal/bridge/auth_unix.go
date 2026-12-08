//go:build !windows

package bridge

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"
)

const maxUnixSocketPathBytes = 99

func listenBridge(shortDir string) (ln net.Listener, sockAddr, cleanupDir string, err error) {
	candidates := []string{
		shortDir,
		os.Getenv("XDG_RUNTIME_DIR"),
		os.TempDir(),
		"/tmp",
	}

	seen := make(map[string]struct{}, len(candidates))
	var lastErr error
	for _, base := range candidates {
		if base == "" {
			continue
		}
		clean, absErr := filepath.Abs(base)
		if absErr != nil {
			lastErr = absErr
			continue
		}
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}

		// Leave headroom for "/jjc-XXXXXXXXXX/s" so sun_path stays strictly < 100 bytes.
		if len(clean)+16 > maxUnixSocketPathBytes {
			continue
		}

		dir, mkErr := os.MkdirTemp(clean, "jjc-")
		if mkErr != nil {
			lastErr = mkErr
			continue
		}
		if chmodErr := os.Chmod(dir, 0o700); chmodErr != nil {
			_ = os.RemoveAll(dir)
			lastErr = chmodErr
			continue
		}

		sockPath := filepath.Join(dir, "b.sock")
		if len(sockPath) > maxUnixSocketPathBytes {
			sockPath = filepath.Join(dir, "s")
		}
		if len(sockPath) > maxUnixSocketPathBytes {
			_ = os.RemoveAll(dir)
			lastErr = fmt.Errorf("bridge: socket path %d bytes exceeds limit", len(sockPath))
			continue
		}

		l, listenErr := net.Listen("unix", sockPath)
		if listenErr != nil {
			_ = os.RemoveAll(dir)
			lastErr = listenErr
			continue
		}
		if chmodErr := os.Chmod(sockPath, 0o600); chmodErr != nil {
			_ = l.Close()
			_ = os.RemoveAll(dir)
			lastErr = chmodErr
			continue
		}
		return l, sockPath, dir, nil
	}

	if lastErr != nil {
		return nil, "", "", fmt.Errorf("bridge: listen unix socket: %w", lastErr)
	}
	return nil, "", "", fmt.Errorf("bridge: no suitable <100 byte socket directory found")
}

func dialBridge(sockAddr string) (net.Conn, error) {
	return net.DialTimeout("unix", sockAddr, 5*time.Second)
}
