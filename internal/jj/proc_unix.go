//go:build unix

package jj

import (
	"os/exec"
	"sync"
	"syscall"
	"time"
)

const pgKillGrace = 50 * time.Millisecond

type procController struct {
	pid    int
	mu     sync.Mutex
	done   bool
	doneCh chan struct{}
}

func hideWindowCmd(cmd *exec.Cmd) {}

func prepareCmd(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

func attachProcess(cmd *exec.Cmd) *procController {
	c := &procController{
		doneCh: make(chan struct{}),
	}
	if cmd.Process != nil {
		c.pid = cmd.Process.Pid
	}
	return c
}

func (c *procController) terminate() {
	if c == nil || c.pid <= 0 {
		return
	}
	c.mu.Lock()
	if c.done {
		c.mu.Unlock()
		return
	}
	_ = syscall.Kill(-c.pid, syscall.SIGTERM)
	c.mu.Unlock()

	timer := time.NewTimer(pgKillGrace)
	defer timer.Stop()

	select {
	case <-c.doneCh:
		return
	case <-timer.C:
	}

	c.mu.Lock()
	if !c.done {
		_ = syscall.Kill(-c.pid, syscall.SIGKILL)
	}
	c.mu.Unlock()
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
	c.mu.Unlock()
}
