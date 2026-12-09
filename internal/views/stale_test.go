package views_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/fakejj"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func TestWorkspace_StaleBannerUpdateStale(t *testing.T) {
	c1 := strings.Repeat("6", 40)
	node := jj.CommitNode{
		CommitID:      c1,
		CommitShort:   jj.Shortest{Prefix: "66", Rest: "666666"},
		ChangeID:      "tttttttttttttttttttttttttttttttt",
		ChangeShort:   jj.Shortest{Prefix: "tt", Rest: "tttttt"},
		WC:            true,
		WorkingCopies: []string{"ws2"},
		Subject:       "initial",
	}

	var stale atomic.Bool
	var describeCalls atomic.Int32
	var updateStaleCalls atomic.Int32
	stale.Store(true)

	runner := &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			if len(args) >= 2 && args[0] == "op" && args[1] == "log" {
				return jj.Result{Stdout: []byte("op1")}, nil
			}
			tpl := argAfter(args, "-T")
			if strings.Contains(tpl, `\"description\":`) {
				return jj.Result{Stdout: []byte(encodeDetailsLine(nodeToDetails(node, "initial")))}, nil
			}
			return jj.Result{}, nil
		},
		OnStream: func(_ context.Context, fn jj.StreamFunc, _ ...string) (jj.Result, error) {
			_ = fn([]byte(encodeLogLine("@ ", node)))
			return jj.Result{}, nil
		},
		OnWrite: func(_ context.Context, args ...string) (jj.Result, error) {
			if len(args) >= 2 && args[0] == "workspace" && args[1] == "update-stale" {
				updateStaleCalls.Add(1)
				stale.Store(false)
				return jj.Result{}, nil
			}
			return jj.Result{}, nil
		},
		OnWriteStdin: func(_ context.Context, _ []byte, args ...string) (jj.Result, error) {
			if len(args) > 0 && args[0] == "describe" {
				describeCalls.Add(1)
				if stale.Load() {
					return jj.Result{}, &jj.CLIError{
						Kind:     jj.ErrStaleWorkingCopy,
						Args:     args,
						ExitCode: 1,
						Stderr:   "Error: The working copy is stale\nHint: Run `jj workspace update-stale` to recover the working copy.",
					}
				}
				return jj.Result{}, nil
			}
			return jj.Result{}, nil
		},
	}

	svc, model := newTestWorkspaceService(t, jj.WorkspaceLayout{
		WorkspaceRoot: "/tmp/stale-ws",
		IsSecondary:   true,
	}, runner)

	tt := ui.NewTester(model.View, 1100, 720)
	t.Cleanup(tt.Close)

	waitUI(t, tt, "initial secondary workspace view", func() bool {
		return tt.HasExactText("ws2@")
	})

	// Before stale, button is absent.
	if tt.HasExactText("Update stale") {
		t.Fatalf("did not expect Update stale button while clean")
	}

	// First write hits stale error -> service flips stale=true and surfaces banner.
	model.DescribeRevision(c1, "blocked while stale")
	waitUI(t, tt, "stale banner and Update stale button appear", func() bool {
		return svc.IsStale() &&
			model.StaleWarning.Peek() != "" &&
			tt.HasExactText("Update stale") &&
			tt.HasExactText("Working copy is stale — automatic snapshots paused.")
	})
	firstCount := describeCalls.Load()

	// Normal writes must be rejected cleanly by writeQueue while stale without invoking jj.
	model.DescribeRevision(c1, "still blocked")
	waitUI(t, tt, "blocked toast shown", func() bool {
		return tt.HasText("working copy is stale") || len(model.Toasts.Items.Peek()) > 0
	})
	if describeCalls.Load() != firstCount {
		t.Fatalf("expected queued write while stale to be rejected without invoking runner (got %d calls, want %d)", describeCalls.Load(), firstCount)
	}

	// Click "Update stale" -> submits AllowStale op, clears stale flag and banner.
	if err := tt.Click("Update stale"); err != nil {
		t.Fatalf("Click Update stale: %v", err)
	}
	waitUI(t, tt, "stale banner cleared after update-stale", func() bool {
		return updateStaleCalls.Load() == 1 && !svc.IsStale() && model.StaleWarning.Peek() == "" && !tt.HasExactText("Update stale")
	})

	// Subsequent normal write succeeds and invokes jj describe.
	model.DescribeRevision(c1, "after recover")
	waitUI(t, tt, "describe succeeds after recovery", func() bool {
		return describeCalls.Load() == firstCount+1
	})

	assertZeroUntracked(t, tt)

	// Also verify Palette entry runs UpdateStaleWorkingCopy when re-marked stale.
	model.NotifyStale(true, "stale again")
	tt.Frame()
	if err := tt.Click("Palette"); err != nil {
		t.Fatalf("Click Palette: %v", err)
	}
	tt.Type("stale")
	waitUI(t, tt, "palette shows Update Stale Working Copy", func() bool {
		return tt.HasExactText("Update Stale Working Copy")
	})
	if err := tt.Click("Update Stale Working Copy"); err != nil {
		t.Fatalf("Click Update Stale Working Copy in palette: %v", err)
	}
	waitUI(t, tt, "palette update-stale ran", func() bool {
		return updateStaleCalls.Load() == 2 && model.StaleWarning.Peek() == ""
	})
}
