package repo_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/M1n-74316D65/jj-cliente/internal/fakejj"
	"github.com/M1n-74316D65/jj-cliente/internal/graph"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
)

func TestService_StreamLog_DefaultNoneMalformedAndGenerationCancel(t *testing.T) {
	t.Run("default_omits_r_none_empty_and_malformed_revset", func(t *testing.T) {
		fk := &fakejj.Runner{
			OnStream: func(_ context.Context, fn jj.StreamFunc, args ...string) (jj.Result, error) {
				if slices.Contains(args, "-r") {
					idx := slices.Index(args, "-r")
					rev := args[idx+1]
					switch rev {
					case "default":
						return jj.Result{}, fmt.Errorf("default must omit -r: %v", args)
					case "none()":
						return jj.Result{}, nil
					case "bad revset((":
						return jj.Result{Stderr: []byte("Error: Failed to parse revset: unexpected token\n")},
							jj.ClassifyError(args, 1, "Error: Failed to parse revset: unexpected token\n")
					}
				}
				line := `@  ` + "\x1f" + `{"commit_id":"1111111111111111111111111111111111111111","change_id":"kkkk","parents":[],"subject":"hello","wc":true}`
				return jj.Result{}, fn([]byte(line))
			},
		}

		svc := repo.NewService(repo.ServiceOptions{
			Version: jj.Version{Major: 0, Minor: 48, Patch: 0},
			Runner:  fk,
		})
		defer svc.Close()

		type streamOut struct {
			rows []jj.LogRow
			err  error
		}
		runRev := func(rev string) streamOut {
			ch := make(chan streamOut, 1)
			svc.StreamLog(rev, 500, func(_ uint64, rows []jj.LogRow, _ graph.Layout, final bool, err error) {
				if final {
					ch <- streamOut{rows: rows, err: err}
				}
			})
			return <-ch
		}

		defOut := runRev("default")
		if defOut.err != nil || len(defOut.rows) != 1 || defOut.rows[0].CommitID != "1111111111111111111111111111111111111111" {
			t.Fatalf("default revset output unexpected: %+v", defOut)
		}

		noneOut := runRev("none()")
		if noneOut.err != nil || len(noneOut.rows) != 0 {
			t.Fatalf("none() expected 0 rows nil err, got %+v", noneOut)
		}

		badOut := runRev("bad revset((")
		var cliErr *jj.CLIError
		if !errors.As(badOut.err, &cliErr) || cliErr.Kind != jj.ErrRevset {
			t.Fatalf("malformed revset err = %v, want ErrRevset", badOut.err)
		}
	})

	t.Run("generation_cancellation_drops_stale_stream", func(t *testing.T) {
		gen1Started := make(chan struct{})
		releaseGen1 := make(chan struct{})
		fk := &fakejj.Runner{
			OnStream: func(ctx context.Context, fn jj.StreamFunc, args ...string) (jj.Result, error) {
				if slices.Contains(args, "slow") {
					close(gen1Started)
					select {
					case <-releaseGen1:
					case <-ctx.Done():
						return jj.Result{}, ctx.Err()
					}
					return jj.Result{}, fn([]byte(`{"commit_id":"stale","change_id":"s","subject":"stale"}`))
				}
				return jj.Result{}, fn([]byte(`{"commit_id":"fresh","change_id":"f","subject":"fresh"}`))
			},
		}

		svc := repo.NewService(repo.ServiceOptions{
			Version: jj.Version{Major: 0, Minor: 48, Patch: 0},
			Runner:  fk,
		})
		defer svc.Close()

		var mu sync.Mutex
		var delivered []uint64
		var finalRows []jj.LogRow
		done2 := make(chan struct{}, 1)

		g1 := svc.StreamLog("slow", 0, func(gen uint64, _ []jj.LogRow, _ graph.Layout, _ bool, _ error) {
			mu.Lock()
			delivered = append(delivered, gen)
			mu.Unlock()
		})
		<-gen1Started

		g2 := svc.StreamLog("fast", 0, func(gen uint64, rows []jj.LogRow, _ graph.Layout, final bool, _ error) {
			mu.Lock()
			delivered = append(delivered, gen)
			if final {
				finalRows = rows
				select {
				case done2 <- struct{}{}:
				default:
				}
			}
			mu.Unlock()
		})
		close(releaseGen1)
		<-done2
		time.Sleep(30 * time.Millisecond)

		mu.Lock()
		defer mu.Unlock()
		if slices.Contains(delivered, g1) {
			t.Fatalf("stale generation %d leaked callbacks: %v", g1, delivered)
		}
		if len(finalRows) != 1 || finalRows[0].CommitID != "fresh" || !slices.Contains(delivered, g2) {
			t.Fatalf("unexpected fresh generation output: %+v delivered=%v", finalRows, delivered)
		}
	})

	t.Run("synthetic_16k_stream_first_batch_under_300ms", func(t *testing.T) {
		const totalRows = 16000
		fk := &fakejj.Runner{
			OnStream: func(ctx context.Context, fn jj.StreamFunc, _ ...string) (jj.Result, error) {
				for i := 0; i < totalRows; i++ {
					if ctx.Err() != nil {
						return jj.Result{}, ctx.Err()
					}
					line := fmt.Sprintf(`○  `+"\x1f"+`{"commit_id":"%040x","change_id":"%032x","parents":[],"subject":"commit %d"}`, i+1, i+1, i)
					if err := fn([]byte(line)); err != nil {
						return jj.Result{}, err
					}
				}
				return jj.Result{}, nil
			},
		}

		svc := repo.NewService(repo.ServiceOptions{
			Version: jj.Version{Major: 0, Minor: 48, Patch: 0},
			Runner:  fk,
		})
		defer svc.Close()

		firstBatchCh := make(chan time.Duration, 1)
		finalCh := make(chan int, 1)
		start := time.Now()
		var once sync.Once
		svc.StreamLog("all()", 0, func(_ uint64, rows []jj.LogRow, _ graph.Layout, final bool, err error) {
			if err != nil {
				t.Error(err)
			}
			if len(rows) > 0 {
				once.Do(func() {
					firstBatchCh <- time.Since(start)
				})
			}
			if final {
				finalCh <- len(rows)
			}
		})

		firstDur := <-firstBatchCh
		if firstDur > 300*time.Millisecond {
			t.Fatalf("first streamed batch took %v (> 300ms budget)", firstDur)
		}
		if got := <-finalCh; got != totalRows {
			t.Fatalf("final streamed row count = %d, want %d", got, totalRows)
		}
	})
}

func TestService_SnapshotWarningAndStaleSuppression(t *testing.T) {
	var staleState []bool
	var snapshotWarns []string
	var snapshotCalls int
	var staleActive bool

	fk := &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			return jj.Result{Stdout: []byte("op1\n")}, nil
		},
		OnWrite: func(_ context.Context, args ...string) (jj.Result, error) {
			snapshotCalls++
			if snapshotCalls == 1 {
				return jj.Result{
					Stderr: []byte("Warning: Refused to snapshot some files: big.bin (2.0 MiB exceeds snapshot.max-new-file-size)"),
				}, nil
			}
			staleActive = true
			return jj.Result{}, jj.ClassifyError(args, 1, "Error: The working copy is stale (not updated since operation abcd1234).\n")
		},
	}

	svc := repo.NewService(repo.ServiceOptions{
		Version: jj.Version{Major: 0, Minor: 48, Patch: 0},
		Runner:  fk,
		OnStaleChanged: func(stale bool, _ string) {
			staleState = append(staleState, stale)
		},
		OnSnapshotWarn: func(msg string) {
			snapshotWarns = append(snapshotWarns, msg)
		},
	})
	defer svc.Close()

	// Call 1: exit 0 with >1 MiB refusal stderr warning.
	if err := svc.SnapshotIfClean(t.Context()); err != nil {
		t.Fatalf("SnapshotIfClean call 1 failed: %v", err)
	}
	if len(snapshotWarns) != 1 {
		t.Fatalf("expected 1 snapshot warning, got %v", snapshotWarns)
	}

	// Call 2: triggers ErrStaleWorkingCopy and sets stale flag.
	if err := svc.SnapshotIfClean(t.Context()); err == nil {
		t.Fatal("expected ErrStaleWorkingCopy on call 2")
	}
	if !svc.IsStale() || !staleActive || !slices.Equal(staleState, []bool{true}) {
		t.Fatalf("expected stale=true, state=%v", staleState)
	}

	// Call 3: must be suppressed while stale is active (snapshotCalls remains 2).
	if err := svc.SnapshotIfClean(t.Context()); err != nil {
		t.Fatalf("suppressed SnapshotIfClean should return nil, got %v", err)
	}
	if snapshotCalls != 2 {
		t.Fatalf("snapshotCalls = %d, want 2 (suppressed while stale)", snapshotCalls)
	}
}
