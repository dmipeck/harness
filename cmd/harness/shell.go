package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"syscall"
)

// runHostShell is a temporary unsandboxed runner. The sandboxing spec replaces it later.
// It starts /bin/sh -c with one command string, uses workspace as cwd, inherits the host
// environment, closes stdin, and returns combined output capped at 32 KiB.
// Canceling ctx stops the command and its process group.
func runHostShell(ctx context.Context, command, workspace string) string {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", command)
	cmd.Dir = workspace
	cmd.Env = os.Environ()
	cmd.Stdin = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	var buf cappedBuffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	_ = cmd.Run()
	return buf.String()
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
