package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// runHostShell is a temporary unsandboxed runner. The sandboxing spec replaces it later.
// It starts /bin/sh -c with one command string, uses workspace as cwd, inherits the host
// environment, closes stdin, applies an optional timeout, and returns combined output capped at 32 KiB.
func runHostShell(command, workspace string, timeout time.Duration) string {
	cmd := exec.Command("/bin/sh", "-c", command)
	cmd.Dir = workspace
	cmd.Env = os.Environ()
	cmd.Stdin = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var buf cappedBuffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if timeout <= 0 {
		_ = cmd.Run()
		return buf.String()
	}
	if err := cmd.Start(); err != nil {
		return buf.String()
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		return buf.String()
	case <-timer.C:
		killProcessGroup(cmd)
		<-done
		return shellTimedOut
	}
}

func killProcessGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}

func defaultWorkspace() string {
	dir, err := os.Getwd()
	if err != nil {
		return "."
	}
	return dir
}

type cappedBuffer struct {
	buf bytes.Buffer
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	remain := shellOutputCap - b.buf.Len()
	if remain > 0 {
		if remain > len(p) {
			remain = len(p)
		}
		_, _ = b.buf.Write(p[:remain])
	}
	return len(p), nil
}

func (b *cappedBuffer) String() string {
	return b.buf.String()
}

var _ io.Writer = (*cappedBuffer)(nil)
