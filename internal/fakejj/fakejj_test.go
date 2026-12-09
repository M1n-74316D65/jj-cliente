package fakejj_test

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/M1n-74316D65/jj-cliente/internal/fakejj"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func TestZeroMyGoBoundary_FakeJJ(t *testing.T) {
	out, err := exec.Command("go", "list", "-test", "-f", `{{.ImportPath}} {{join .Deps " "}}`, "github.com/M1n-74316D65/jj-cliente/internal/fakejj").CombinedOutput()
	if err != nil {
		t.Fatalf("go list failed: %v\n%s", err, out)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if strings.Contains(line, "github.com/egoist/mygo") {
			t.Fatalf("MyGo dependency forbidden in internal/fakejj: %s", line)
		}
	}
}

func TestFakeJJ_ReadWriteStreamAndCallRecording(t *testing.T) {
	var r jj.Runner
	fr := &fakejj.Runner{}
	r = fr

	fr.QueueRead(jj.Result{
		Stdout:   []byte(`{"commit_id":"abc"}` + "\n"),
		Stderr:   []byte("exit-0 warning\n"),
		Command:  "jj log",
		Duration: 5 * time.Millisecond,
	}, nil)
	fr.QueueWrite(jj.Result{
		Stderr:   []byte("Dry-run requested, not pushing.\n"),
		Command:  "jj git push --dry-run",
		Duration: 8 * time.Millisecond,
	}, nil)
	fr.QueueStream(jj.Result{
		Stdout: []byte("line-1\r\nline-2\n"),
		Stderr: []byte("stream-stderr"),
	}, nil)

	res, err := r.Read(t.Context(), "log", "-r", "@")
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if string(res.Stdout) != "{\"commit_id\":\"abc\"}\n" || string(res.Stderr) != "exit-0 warning\n" {
		t.Fatalf("unexpected Read result: %+v", res)
	}

	wRes, err := r.Write(t.Context(), "git", "push", "--dry-run")
	if err != nil {
		t.Fatalf("Write failed: %v", err)
	}
	if string(wRes.Stderr) != "Dry-run requested, not pushing.\n" {
		t.Fatalf("unexpected Write result: %+v", wRes)
	}

	var streamed []string
	sRes, err := r.Stream(t.Context(), func(line []byte) error {
		streamed = append(streamed, string(line))
		return nil
	}, "log", "--no-graph")
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}
	if !reflect.DeepEqual(streamed, []string{"line-1", "line-2"}) {
		t.Fatalf("streamed = %#v, want [line-1 line-2]", streamed)
	}
	if string(sRes.Stderr) != "stream-stderr" {
		t.Fatalf("stream stderr = %q", string(sRes.Stderr))
	}

	wantCalls := [][]string{
		{"log", "-r", "@"},
		{"git", "push", "--dry-run"},
		{"log", "--no-graph"},
	}
	if !reflect.DeepEqual(fr.Calls, wantCalls) {
		t.Fatalf("Calls = %#v, want %#v", fr.Calls, wantCalls)
	}
	if !reflect.DeepEqual(fr.RecordedCalls(), wantCalls) {
		t.Fatalf("RecordedCalls() = %#v, want %#v", fr.RecordedCalls(), wantCalls)
	}
}

func TestFakeJJ_HandlersCancelReadOnlyAndRace(t *testing.T) {
	t.Run("handlers_fallback_and_read_only_at_op", func(t *testing.T) {
		fr := &fakejj.Runner{
			OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
				return jj.Result{Stdout: []byte(strings.Join(args, " "))}, nil
			},
			ReadOnlyAtOp: true,
		}

		res, err := fr.Read(t.Context(), "status")
		if err != nil || string(res.Stdout) != "status" {
			t.Fatalf("OnRead failed: res=%+v err=%v", res, err)
		}

		_, err = fr.Write(t.Context(), "describe", "-m", "nope")
		var cliErr *jj.CLIError
		if !errors.As(err, &cliErr) || cliErr.Kind != jj.ErrReadOnlyAtOp {
			t.Fatalf("expected ErrReadOnlyAtOp, got %v", err)
		}
	})

	t.Run("stream_stops_on_callback_error_and_ctx_cancel", func(t *testing.T) {
		fr := &fakejj.Runner{}
		fr.QueueStream(jj.Result{Stdout: []byte("a\nb\nc\n")}, nil)

		stopErr := errors.New("stop early")
		var lines []string
		_, err := fr.Stream(t.Context(), func(line []byte) error {
			lines = append(lines, string(line))
			if len(lines) == 2 {
				return stopErr
			}
			return nil
		}, "log")
		if !errors.Is(err, stopErr) {
			t.Fatalf("expected %v, got %v", stopErr, err)
		}
		if !reflect.DeepEqual(lines, []string{"a", "b"}) {
			t.Fatalf("lines = %#v, want [a b]", lines)
		}

		fr.QueueStream(jj.Result{Stdout: []byte("1\n2\n3\n")}, nil)
		ctx, cancel := context.WithCancel(t.Context())
		var got []string
		_, err = fr.Stream(ctx, func(line []byte) error {
			got = append(got, string(line))
			cancel()
			return nil
		}, "log")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if !reflect.DeepEqual(got, []string{"1"}) {
			t.Fatalf("got = %#v, want [1]", got)
		}
	})

	t.Run("concurrent_calls_race_safe", func(t *testing.T) {
		fr := &fakejj.Runner{
			OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
				return jj.Result{Stdout: []byte("ok")}, nil
			},
			OnWrite: func(_ context.Context, args ...string) (jj.Result, error) {
				return jj.Result{Stdout: []byte("ok")}, nil
			},
		}
		var wg sync.WaitGroup
		for i := 0; i < 16; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				if idx%2 == 0 {
					_, _ = fr.Read(t.Context(), "log")
				} else {
					_, _ = fr.Write(t.Context(), "status")
				}
			}(i)
		}
		wg.Wait()
		if len(fr.RecordedCalls()) != 16 {
			t.Fatalf("len(RecordedCalls) = %d, want 16", len(fr.RecordedCalls()))
		}
	})

	t.Run("nil_runner_and_unscripted_errors", func(t *testing.T) {
		var nilRunner *fakejj.Runner
		if _, err := nilRunner.Read(t.Context(), "log"); err == nil {
			t.Fatal("expected error from nil Runner.Read")
		}
		if _, err := nilRunner.Write(t.Context(), "new"); err == nil {
			t.Fatal("expected error from nil Runner.Write")
		}
		if _, err := nilRunner.Stream(t.Context(), nil, "log"); err == nil {
			t.Fatal("expected error from nil Runner.Stream")
		}
		empty := &fakejj.Runner{}
		if _, err := empty.Read(t.Context(), "status"); err == nil {
			t.Fatal("expected unscripted error from Read")
		}
		if _, err := empty.Write(t.Context(), "new"); err == nil {
			t.Fatal("expected unscripted error from Write")
		}
		if _, err := empty.Stream(t.Context(), nil, "log"); err == nil {
			t.Fatal("expected unscripted error from Stream")
		}
	})

	t.Run("write_stdin_recording_queue_handler_and_readonly", func(t *testing.T) {
		fr := &fakejj.Runner{}
		var sw jj.StdinWriter = fr
		fr.QueueWriteStdin(jj.Result{Command: "jj describe --stdin"}, nil)
		res, err := sw.WriteStdin(t.Context(), []byte("JJ: hello\r\nworld"), "describe", "-r", "c1", "--stdin")
		if err != nil || res.Command != "jj describe --stdin" {
			t.Fatalf("QueueWriteStdin failed: res=%+v err=%v", res, err)
		}

		fr.OnWriteStdin = func(_ context.Context, stdin []byte, args ...string) (jj.Result, error) {
			return jj.Result{Stdout: stdin}, nil
		}
		res2, err := fr.WriteStdin(t.Context(), []byte("second"), "describe", "-r", "c2", "--stdin")
		if err != nil || string(res2.Stdout) != "second" {
			t.Fatalf("OnWriteStdin failed: res=%+v err=%v", res2, err)
		}

		stdins := fr.RecordedCallStdins()
		if len(stdins) != 2 || string(stdins[0]) != "JJ: hello\r\nworld" || string(stdins[1]) != "second" {
			t.Fatalf("RecordedCallStdins = %q", stdins)
		}

		fr.ReadOnlyAtOp = true
		_, err = fr.WriteStdin(t.Context(), []byte("blocked"), "describe", "-r", "c3", "--stdin")
		var cliErr *jj.CLIError
		if !errors.As(err, &cliErr) || cliErr.Kind != jj.ErrReadOnlyAtOp {
			t.Fatalf("expected ErrReadOnlyAtOp from WriteStdin, got %v", err)
		}
	})
}
