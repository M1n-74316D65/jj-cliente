//go:build unix

package app_test

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
)

func indexOfCleanPath(pathList, target string) int {
	cleanTarget := filepath.Clean(target)
	for i, entry := range filepath.SplitList(pathList) {
		if filepath.Clean(entry) == cleanTarget {
			return i
		}
	}
	return -1
}

func TestResolveUserPATH_UnixLoginShellDiscovery(t *testing.T) {
	t.Run("noisy_login_shell_evals_command_and_recovers_jj", func(t *testing.T) {
		root := t.TempDir()
		home := filepath.Join(root, "home")
		shellBin := filepath.Join(root, "shellbin")
		if err := os.MkdirAll(home, 0o755); err != nil {
			t.Fatalf("mkdir home: %v", err)
		}
		wantJJ := writeFakeExecutable(t, shellBin, "jj")

		mockShell := filepath.Join(root, "mock-shell.sh")
		script := fmt.Sprintf(`#!/bin/sh
echo "MOTD banner line 1"
echo "Last login: today"
if [ "$1" = "-l" ] && [ "$2" = "-c" ]; then
  PATH=%q:"$PATH"
  export PATH
  eval "$3"
fi
`, shellBin)
		if err := os.WriteFile(mockShell, []byte(script), 0o755); err != nil {
			t.Fatalf("write mock shell: %v", err)
		}

		got := app.ResolveUserPATH([]string{
			"PATH=/usr/bin:/bin",
			"HOME=" + home,
			"SHELL=" + mockShell,
		})
		assertNoEmptyOrDuplicateEntries(t, got)

		if strings.Contains(got, "MOTD") || strings.Contains(got, "Last login") {
			t.Fatalf("banner text leaked into PATH: %q", got)
		}
		if !containsCleanPath(got, shellBin) {
			t.Fatalf("resolved PATH %q missing shell-discovered dir %q", got, shellBin)
		}
		if idxShell, idxUsrBin := indexOfCleanPath(got, shellBin), indexOfCleanPath(got, "/usr/bin"); idxShell < 0 || idxUsrBin < 0 || idxShell > idxUsrBin {
			t.Fatalf("expected shell-discovered path %q (%d) before minimal /usr/bin (%d) in %q", shellBin, idxShell, idxUsrBin, got)
		}

		bin, err := app.FindJJBinary(got)
		if err != nil {
			t.Fatalf("FindJJBinary(%q) failed: %v", got, err)
		}
		if filepath.Clean(bin) != filepath.Clean(wantJJ) {
			t.Fatalf("FindJJBinary = %q, want %q", bin, wantJJ)
		}
	})

	t.Run("simple_mock_shell_ignoring_args", func(t *testing.T) {
		root := t.TempDir()
		shellBin := filepath.Join(root, "simplebin")
		wantJJ := writeFakeExecutable(t, shellBin, "jj")

		mockShell := filepath.Join(root, "simple-shell.sh")
		script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' '%s:/usr/bin'\n", shellBin)
		if err := os.WriteFile(mockShell, []byte(script), 0o755); err != nil {
			t.Fatalf("write simple shell: %v", err)
		}

		got := app.ResolveUserPATH([]string{
			"PATH=/usr/bin:/bin",
			"HOME=" + root,
			"SHELL=" + mockShell,
		})
		assertNoEmptyOrDuplicateEntries(t, got)

		bin, err := app.FindJJBinary(got)
		if err != nil {
			t.Fatalf("FindJJBinary(%q) failed: %v", got, err)
		}
		if filepath.Clean(bin) != filepath.Clean(wantJJ) {
			t.Fatalf("FindJJBinary = %q, want %q", bin, wantJJ)
		}
	})

	t.Run("real_bin_sh_login_probe", func(t *testing.T) {
		if _, err := os.Stat("/bin/sh"); err != nil {
			t.Skip("/bin/sh not present")
		}
		home := t.TempDir()
		got := app.ResolveUserPATH([]string{
			"PATH=/usr/bin:/bin",
			"HOME=" + home,
			"SHELL=/bin/sh",
		})
		assertNoEmptyOrDuplicateEntries(t, got)
		if !containsCleanPath(got, "/usr/bin") || !containsCleanPath(got, filepath.Join(home, ".local", "bin")) {
			t.Fatalf("resolved PATH %q missing expected dirs", got)
		}
	})

	t.Run("unmatched_start_marker_discarded", func(t *testing.T) {
		root := t.TempDir()
		home := filepath.Join(root, "home")
		mockShell := filepath.Join(root, "unmatched.sh")
		script := "#!/bin/sh\nprintf 'banner\\n__JJC_PATH_START__/corrupt/unmatched\\n'\n"
		if err := os.WriteFile(mockShell, []byte(script), 0o755); err != nil {
			t.Fatalf("write unmatched shell: %v", err)
		}

		got := app.ResolveUserPATH([]string{
			"PATH=/usr/bin:/bin",
			"HOME=" + home,
			"SHELL=" + mockShell,
		})
		assertNoEmptyOrDuplicateEntries(t, got)
		if strings.Contains(got, "__JJC_PATH_START__") || strings.Contains(got, "/corrupt/unmatched") {
			t.Fatalf("unmatched marker output leaked into PATH: %q", got)
		}
	})

	t.Run("truncated_output_with_unmatched_marker_discarded", func(t *testing.T) {
		root := t.TempDir()
		home := filepath.Join(root, "home")
		mockShell := filepath.Join(root, "truncated.sh")
		// Emit >1 MiB with an unmatched start marker whose end marker sits past the 1 MiB cap.
		script := `#!/bin/sh
s="aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
i=0
while [ "$i" -lt 15 ]; do
  s="$s$s"
  i=$((i + 1))
done
printf '__JJC_PATH_START__/corrupt/truncated:%s__JJC_PATH_END__\n' "$s"
`
		if err := os.WriteFile(mockShell, []byte(script), 0o755); err != nil {
			t.Fatalf("write truncated shell: %v", err)
		}

		got := app.ResolveUserPATH([]string{
			"PATH=/usr/bin:/bin",
			"HOME=" + home,
			"SHELL=" + mockShell,
		})
		assertNoEmptyOrDuplicateEntries(t, got)
		if strings.Contains(got, "__JJC_PATH_START__") || strings.Contains(got, "/corrupt/truncated") {
			t.Fatalf("truncated shell output leaked into PATH: %q", got)
		}
	})
}

func TestExtractShellPATH_TruncatedAndUnmatchedMarkers(t *testing.T) {
	cases := []struct {
		name      string
		out       string
		truncated bool
		want      string
	}{
		{
			name:      "unmatched_start_marker_untruncated",
			out:       "banner\n__JJC_PATH_START__/corrupt/path\n",
			truncated: false,
			want:      "",
		},
		{
			name:      "unmatched_start_marker_truncated_with_last_line",
			out:       "__JJC_PATH_START__/corrupt/path\n/should/not/fallback\n",
			truncated: true,
			want:      "",
		},
		{
			name:      "complete_marker_then_unmatched_start_marker",
			out:       "__JJC_PATH_START__/good__JJC_PATH_END__\n__JJC_PATH_START__/partial",
			truncated: false,
			want:      "",
		},
		{
			name:      "truncated_without_markers_never_falls_back_to_last_line",
			out:       "noise\n/should/not/fallback\n",
			truncated: true,
			want:      "",
		},
		{
			name:      "complete_marker_before_trailing_truncation",
			out:       "banner\n__JJC_PATH_START__/ok/bin:/usr/bin__JJC_PATH_END__\ntrailing",
			truncated: true,
			want:      "/ok/bin:/usr/bin",
		},
		{
			name:      "simple_untruncated_output_without_markers",
			out:       "/mock/bin:/usr/bin\n",
			truncated: false,
			want:      "/mock/bin:/usr/bin",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := app.ExtractShellPATHForTest(tc.out, tc.truncated); got != tc.want {
				t.Fatalf("ExtractShellPATHForTest(%q, %v) = %q, want %q", tc.out, tc.truncated, got, tc.want)
			}
		})
	}
}

func TestResolveUserPATH_UnixBrokenShellFallbacks(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	cargoBin := filepath.Join(home, ".cargo", "bin")
	wantJJ := writeFakeExecutable(t, cargoBin, "jj")

	restore := app.SetStandardPATHDirsForTest(func([]string) []string {
		return isolatedStandardDirsForTest(t, home)
	})
	t.Cleanup(restore)

	nonExecShell := filepath.Join(root, "nonexec.sh")
	if err := os.WriteFile(nonExecShell, []byte("#!/bin/sh\necho /bad\n"), 0o644); err != nil {
		t.Fatalf("write non-exec shell: %v", err)
	}

	failingShell := filepath.Join(root, "fail.sh")
	if err := os.WriteFile(failingShell, []byte("#!/bin/sh\nprintf '/should/not/be/used'\nexit 1\n"), 0o755); err != nil {
		t.Fatalf("write failing shell: %v", err)
	}

	cases := []struct {
		name     string
		shell    string
		setShell bool
	}{
		{name: "unset_shell", setShell: false},
		{name: "empty_shell", shell: "", setShell: true},
		{name: "whitespace_shell", shell: "   \t ", setShell: true},
		{name: "missing_shell", shell: filepath.Join(root, "no-such-shell"), setShell: true},
		{name: "directory_shell", shell: root, setShell: true},
		{name: "non_executable_shell", shell: nonExecShell, setShell: true},
		{name: "nonzero_exit_shell", shell: failingShell, setShell: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := []string{
				"PATH=/usr/bin:/bin",
				"HOME=" + home,
			}
			if tc.setShell {
				env = append(env, "SHELL="+tc.shell)
			}

			got := app.ResolveUserPATH(env)
			assertNoEmptyOrDuplicateEntries(t, got)

			if containsCleanPath(got, "/should/not/be/used") {
				t.Fatalf("failing shell output leaked into PATH: %q", got)
			}
			bin, err := app.FindJJBinary(got)
			if err != nil {
				t.Fatalf("FindJJBinary(%q) failed: %v", got, err)
			}
			if filepath.Clean(bin) != filepath.Clean(wantJJ) {
				t.Fatalf("FindJJBinary = %q, want %q", bin, wantJJ)
			}
		})
	}
}

func TestResolveUserPATH_UnixHangingShellTimeoutAndProcessCleanup(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	localBin := filepath.Join(home, ".local", "bin")
	wantJJ := writeFakeExecutable(t, localBin, "jj")

	restore := app.SetStandardPATHDirsForTest(func([]string) []string {
		return isolatedStandardDirsForTest(t, home)
	})
	t.Cleanup(restore)

	pidFile := filepath.Join(root, "grandchild.pid")
	hangingShell := filepath.Join(root, "hang.sh")
	// Spawn a child sleep that ignores SIGTERM to verify SIGKILL process-group cleanup
	// as well as bounded 1.5s timeout without blocking on open stdout pipes.
	script := fmt.Sprintf(`#!/bin/sh
trap '' TERM
sleep 30 &
echo $! > %q
wait
printf '/never/reached'
`, pidFile)
	if err := os.WriteFile(hangingShell, []byte(script), 0o755); err != nil {
		t.Fatalf("write hanging shell: %v", err)
	}

	runtime.Gosched()
	goroutinesBefore := runtime.NumGoroutine()

	start := time.Now()
	got := app.ResolveUserPATH([]string{
		"PATH=/usr/bin:/bin",
		"HOME=" + home,
		"SHELL=" + hangingShell,
	})
	elapsed := time.Since(start)

	if elapsed < 1400*time.Millisecond {
		t.Fatalf("ResolveUserPATH returned too quickly (%v), expected ~1.5s bounded timeout", elapsed)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("ResolveUserPATH blocked too long (%v), expected bounded ~1.5s timeout", elapsed)
	}

	assertNoEmptyOrDuplicateEntries(t, got)
	if containsCleanPath(got, "/never/reached") {
		t.Fatalf("timed-out shell output leaked into PATH: %q", got)
	}

	bin, err := app.FindJJBinary(got)
	if err != nil {
		t.Fatalf("FindJJBinary(%q) failed after timeout fallback: %v", got, err)
	}
	if filepath.Clean(bin) != filepath.Clean(wantJJ) {
		t.Fatalf("FindJJBinary = %q, want %q", bin, wantJJ)
	}

	rawPID, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("read grandchild pidfile: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(rawPID)))
	if err != nil || pid <= 0 {
		t.Fatalf("invalid grandchild pid %q: %v", string(rawPID), err)
	}

	// Give OS brief moment to reap SIGKILLed grandchild if needed, then verify dead.
	deadline := time.Now().Add(1 * time.Second)
	for {
		err := syscall.Kill(pid, 0)
		if err == syscall.ESRCH {
			break
		}
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("grandchild sleep process %d survived hanging shell timeout (err=%v)", pid, err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Verify probe watcher/pipe goroutines exited cleanly.
	gDeadline := time.Now().Add(250 * time.Millisecond)
	for runtime.NumGoroutine() > goroutinesBefore && time.Now().Before(gDeadline) {
		runtime.Gosched()
		time.Sleep(5 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > goroutinesBefore {
		t.Fatalf("goroutine count grew across hanging shell probe: before=%d after=%d", goroutinesBefore, after)
	}
}
