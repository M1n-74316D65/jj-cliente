//go:build unix

package app

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	shellProbeTimeout   = 1500 * time.Millisecond
	shellKillGrace      = 25 * time.Millisecond
	shellWaitDelay      = 100 * time.Millisecond
	maxShellOutputBytes = 1 << 20
	pathStartMarker     = "__JJC_PATH_START__"
	pathEndMarker       = "__JJC_PATH_END__"
)

func envKeyEqual(a, b string) bool {
	return a == b
}

func normalizePathKey(cleaned string) string {
	return cleaned
}

func shouldPrependDiscovered(envEntries []string) bool {
	if len(envEntries) == 0 {
		return true
	}
	for _, entry := range envEntries {
		switch filepath.Clean(entry) {
		case "/usr/bin", "/bin", "/usr/sbin", "/sbin":
		default:
			return false
		}
	}
	return true
}

func discoverUserPATH(baseEnv []string) []string {
	shell, ok := lookupEnv(baseEnv, "SHELL")
	if !ok {
		return nil
	}
	shell = strings.TrimSpace(shell)
	if shell == "" {
		return nil
	}
	shell = resolveShellBinary(shell, baseEnv)
	if shell == "" {
		return nil
	}

	probeOut := probeLoginShellPATH(shell, baseEnv, shellProbeTimeout)
	return splitNonEmptyPATH(probeOut)
}

func resolveShellBinary(shell string, baseEnv []string) string {
	if strings.ContainsRune(shell, '/') {
		return shell
	}
	envPATH, _ := lookupEnv(baseEnv, "PATH")
	for _, dir := range splitNonEmptyPATH(envPATH) {
		candidate := joinBinaryCandidate(dir, shell)
		if found, err := exec.LookPath(candidate); err == nil {
			return found
		}
	}
	return ""
}

func shellProbeArgs(shell string) []string {
	switch filepath.Base(shell) {
	case "fish":
		return []string{"-l", "-c", "printf '" + pathStartMarker + "%s" + pathEndMarker + "' (string join : -- $PATH)"}
	case "nu":
		return []string{"-l", "-c", `print $"` + pathStartMarker + `($env.PATH | str join (char esep))` + pathEndMarker + `"`}
	default:
		return []string{"-l", "-c", `printf '` + pathStartMarker + `%s` + pathEndMarker + `' "$PATH"`}
	}
}

func probeLoginShellPATH(shell string, baseEnv []string, timeout time.Duration) string {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.Command(shell, shellProbeArgs(shell)...)
	if len(baseEnv) > 0 {
		cmd.Env = append([]string(nil), baseEnv...)
	} else {
		cmd.Env = []string{}
	}
	cmd.Stdin = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = shellWaitDelay

	stdout := &limitedBuffer{max: maxShellOutputBytes}
	stderr := &limitedBuffer{max: 64 << 10}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	if err := cmd.Start(); err != nil {
		return ""
	}

	pid := 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
	}

	doneCh := make(chan struct{})
	var mu sync.Mutex
	exited := false

	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		select {
		case <-ctx.Done():
			mu.Lock()
			if exited || pid <= 0 {
				mu.Unlock()
				return
			}
			_ = syscall.Kill(-pid, syscall.SIGTERM)
			mu.Unlock()

			t := time.NewTimer(shellKillGrace)
			defer t.Stop()
			select {
			case <-doneCh:
				return
			case <-t.C:
				mu.Lock()
				if !exited {
					_ = syscall.Kill(-pid, syscall.SIGKILL)
				}
				mu.Unlock()
			}
		case <-doneCh:
		}
	}()

	waitErr := cmd.Wait()
	mu.Lock()
	if !exited {
		exited = true
		close(doneCh)
	}
	mu.Unlock()
	<-watchDone

	if waitErr != nil || ctx.Err() != nil {
		return ""
	}
	return extractShellPATH(stdout.buf.String(), stdout.truncated)
}

func extractShellPATH(out string, truncated bool) string {
	if start := strings.LastIndex(out, pathStartMarker); start >= 0 {
		rest := out[start+len(pathStartMarker):]
		if end := strings.Index(rest, pathEndMarker); end >= 0 {
			return strings.Trim(rest[:end], "\r\n")
		}
		// Start marker present without matching end marker (truncated or malformed):
		// never fall back to raw or last-line parsing.
		return ""
	}
	if truncated {
		return ""
	}
	trimmed := strings.TrimSpace(out)
	if trimmed == "" {
		return ""
	}
	if !strings.ContainsAny(trimmed, "\r\n") {
		return trimmed
	}
	lines := strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return line
		}
	}
	return ""
}

func standardPATHDirs(baseEnv []string) []string {
	home := resolveUnixHome(baseEnv)

	dirs := []string{
		"/opt/homebrew/bin",
		"/usr/local/bin",
	}
	if runtime.GOOS != "darwin" {
		dirs = append(dirs, "/home/linuxbrew/.linuxbrew/bin")
		if home != "" {
			dirs = append(dirs, filepath.Join(home, ".linuxbrew", "bin"))
		}
	}
	if cargoHome, ok := lookupEnv(baseEnv, "CARGO_HOME"); ok && strings.TrimSpace(cargoHome) != "" {
		dirs = append(dirs, filepath.Join(cargoHome, "bin"))
	}
	if home != "" {
		dirs = append(dirs,
			filepath.Join(home, ".cargo", "bin"),
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".nix-profile", "bin"),
		)
	}
	dirs = append(dirs, "/nix/var/nix/profiles/default/bin")
	if runtime.GOOS != "darwin" {
		dirs = append(dirs, "/run/current-system/sw/bin")
	}
	dirs = append(dirs, "/usr/bin", "/bin")
	return dirs
}

func resolveUnixHome(baseEnv []string) string {
	if home, ok := lookupEnv(baseEnv, "HOME"); ok {
		return strings.TrimSpace(home)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

type limitedBuffer struct {
	buf       bytes.Buffer
	max       int
	truncated bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.max > 0 {
		if l.buf.Len() < l.max {
			rem := l.max - l.buf.Len()
			if len(p) <= rem {
				l.buf.Write(p)
			} else {
				l.buf.Write(p[:rem])
				l.truncated = true
			}
		} else if len(p) > 0 {
			l.truncated = true
		}
	}
	return len(p), nil
}
