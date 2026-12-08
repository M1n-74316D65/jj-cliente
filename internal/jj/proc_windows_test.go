//go:build windows

package jj

import (
	"os/exec"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

func TestHideWindowCmd(t *testing.T) {
	t.Run("nil_cmd_noop", func(t *testing.T) {
		hideWindowCmd(nil)
	})

	t.Run("nil_sys_proc_attr", func(t *testing.T) {
		cmd := exec.Command("jj", "--version")
		hideWindowCmd(cmd)
		if cmd.SysProcAttr == nil {
			t.Fatal("expected non-nil SysProcAttr")
		}
		if !cmd.SysProcAttr.HideWindow {
			t.Fatal("expected HideWindow == true")
		}
		if cmd.SysProcAttr.CreationFlags&windows.CREATE_UNICODE_ENVIRONMENT == 0 {
			t.Fatalf("expected CREATE_UNICODE_ENVIRONMENT flag set, got %#x", cmd.SysProcAttr.CreationFlags)
		}
	})

	t.Run("preserves_existing_sys_proc_attr", func(t *testing.T) {
		cmd := exec.Command("jj", "--version")
		cmd.SysProcAttr = &syscall.SysProcAttr{
			NoInheritHandles: true,
			CreationFlags:    windows.CREATE_NEW_PROCESS_GROUP,
		}
		hideWindowCmd(cmd)
		if !cmd.SysProcAttr.HideWindow {
			t.Fatal("expected HideWindow == true")
		}
		if !cmd.SysProcAttr.NoInheritHandles {
			t.Fatal("expected existing NoInheritHandles preserved")
		}
		wantFlags := uint32(windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_UNICODE_ENVIRONMENT)
		if cmd.SysProcAttr.CreationFlags != wantFlags {
			t.Fatalf("CreationFlags = %#x, want %#x", cmd.SysProcAttr.CreationFlags, wantFlags)
		}
	})

	t.Run("prepare_cmd_sets_hide_window", func(t *testing.T) {
		cmd := exec.Command("jj", "status")
		prepareCmd(cmd)
		if cmd.SysProcAttr == nil || !cmd.SysProcAttr.HideWindow {
			t.Fatal("expected prepareCmd to set HideWindow == true")
		}
		if cmd.SysProcAttr.CreationFlags&windows.CREATE_UNICODE_ENVIRONMENT == 0 {
			t.Fatalf("expected CREATE_UNICODE_ENVIRONMENT flag set, got %#x", cmd.SysProcAttr.CreationFlags)
		}
	})
}
