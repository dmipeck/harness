package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// runHostShell is a temporary unsandboxed runner. The sandboxing spec replaces it later.
// It starts /bin/sh -c with one command string, uses workspace as cwd, inherits the host
// environment, closes stdin, applies an optional timeout, and returns combined output capped at 32 KiB.
// onChunk receives each newly capped fragment while the process still runs (may be nil).
// A failure to start the command is returned as an error.
// Canceling ctx or reaching the timeout stops the command and its process group.
func runHostShell(ctx context.Context, command, workspace string, timeout time.Duration, onChunk func(string)) (string, error) {
	cmd := exec.Command("/bin/sh", "-c", command)
	cmd.Dir = workspace
	cmd.Env = os.Environ()
	cmd.Stdin = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	buf := cappedBuffer{onChunk: onChunk}
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Start(); err != nil {
		return "", err
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()

	var timeoutC <-chan time.Time
	if timeout > 0 {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		timeoutC = timer.C
	}

	select {
	case <-done:
		return buf.String(), nil
	case <-ctx.Done():
		killProcessGroup(cmd)
		<-done
		return buf.String(), nil
	case <-timeoutC:
		killProcessGroup(cmd)
		<-done
		return shellTimedOut, nil
	}
}

func killProcessGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}

func workspaceMissing(path string) bool {
	if path == "" {
		return true
	}
	info, err := os.Stat(path)
	return err != nil || !info.IsDir()
}

func defaultWorkspace() string {
	dir, err := os.Getwd()
	if err != nil {
		return "."
	}
	return dir
}

type cappedBuffer struct {
	buf     bytes.Buffer
	onChunk func(string)
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	remain := shellOutputCap - b.buf.Len()
	if remain > 0 {
		if remain > len(p) {
			remain = len(p)
		}
		written := p[:remain]
		_, _ = b.buf.Write(written)
		if b.onChunk != nil && len(written) > 0 {
			b.onChunk(string(written))
		}
	}
	return len(p), nil
}

func (b *cappedBuffer) String() string {
	return b.buf.String()
}

var _ io.Writer = (*cappedBuffer)(nil)
