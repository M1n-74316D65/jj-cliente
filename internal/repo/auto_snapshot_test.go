package repo

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/M1n-74316D65/jj-cliente/internal/fakejj"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func TestService_AutoSnapshotToggleGatesWorkspaceEvents(t *testing.T) {
	var snapshots atomic.Int32
	fk := &fakejj.Runner{
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			return jj.Result{Stdout: []byte("op1\n")}, nil
		},
		OnWrite: func(_ context.Context, args ...string) (jj.Result, error) {
			snapshots.Add(1)
			return jj.Result{}, nil
		},
	}

	svc := NewService(ServiceOptions{
		Version:          jj.Version{Major: 0, Minor: 48, Patch: 0},
		Runner:           fk,
		SnapshotDebounce: 10 * time.Millisecond,
	})
	defer svc.Close()

	if !svc.AutoSnapshot() {
		t.Fatalf("expected AutoSnapshot to default to true")
	}

	svc.SetAutoSnapshot(false)
	if svc.AutoSnapshot() {
		t.Fatalf("expected AutoSnapshot to be false after SetAutoSnapshot(false)")
	}
	svc.handleWorkspaceEvent()
	time.Sleep(50 * time.Millisecond)
	if got := snapshots.Load(); got != 0 {
		t.Fatalf("expected 0 snapshots while AutoSnapshot disabled, got %d", got)
	}

	svc.SetAutoSnapshot(true)
	svc.handleWorkspaceEvent()
	deadline := time.Now().Add(time.Second)
	for snapshots.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := snapshots.Load(); got == 0 {
		t.Fatalf("expected snapshot to fire after SetAutoSnapshot(true)")
	}
}
