//go:build windows

package jj

import (
	"os"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type procController struct {
	job    windows.Handle
	proc   *os.Process
	mu     sync.Mutex
	done   bool
	doneCh chan struct{}
}

func hideWindowCmd(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_UNICODE_ENVIRONMENT
}

func prepareCmd(cmd *exec.Cmd) {
	hideWindowCmd(cmd)
}

func attachProcess(cmd *exec.Cmd) *procController {
	c := &procController{
		proc:   cmd.Process,
		doneCh: make(chan struct{}),
	}
	if cmd.Process == nil {
		return c
	}

	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return c
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return c
	}

	var assignErr error
	if handleErr := cmd.Process.WithHandle(func(h uintptr) {
		assignErr = windows.AssignProcessToJobObject(job, windows.Handle(h))
	}); handleErr != nil || assignErr != nil {
		_ = windows.CloseHandle(job)
		return c
	}

	c.job = job
	return c
}

func (c *procController) terminate() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.done {
		c.mu.Unlock()
		return
	}
	job := c.job
	c.job = 0
	proc := c.proc
	c.mu.Unlock()

	if job != 0 {
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.CloseHandle(job)
		return
	}
	if proc != nil {
		_ = proc.Kill()
	}
}

func (c *procController) markDone() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if !c.done {
		c.done = true
		close(c.doneCh)
	}
	job := c.job
	c.job = 0
	c.mu.Unlock()

	if job != 0 {
		_ = windows.CloseHandle(job)
	}
}
