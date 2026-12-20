//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

type v65ProbeExecutable struct {
	path   string
	digest []byte
}

var errV65ProbeExecutable = errors.New("approved diagnostic executable unavailable or mismatched")

// The local tool directory is part of the trusted installation. Refuse links,
// writable shared paths (other than a sticky ancestor), elevated bits/caps,
// and non-regular files; recheck the digest immediately before every use.
func (t *v65ProbeExecutable) verify() error {
	if t == nil || os.Geteuid() == 0 || t.path == "" || filepath.Clean(t.path) != t.path {
		return errV65ProbeExecutable
	}
	real, err := filepath.EvalSymlinks(t.path)
	if err != nil || real != t.path {
		return errV65ProbeExecutable
	}
	for dir := filepath.Dir(t.path); ; dir = filepath.Dir(dir) {
		info, e := os.Stat(dir)
		if e != nil || !info.IsDir() || info.Mode().Perm()&022 != 0 && info.Mode()&os.ModeSticky == 0 {
			return errV65ProbeExecutable
		}
		if dir == "/" {
			break
		}
	}
	src, err := os.Open(t.path)
	if err != nil {
		return errV65ProbeExecutable
	}
	defer src.Close()
	info, err := src.Stat()
	const imageLimit = 32 << 20
	if err != nil || !info.Mode().IsRegular() || info.Size() < 4 || info.Size() > imageLimit ||
		info.Mode()&0111 == 0 || info.Mode()&022 != 0 || info.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0 {
		return errV65ProbeExecutable
	}
	if _, e := unix.Fgetxattr(int(src.Fd()), "security.capability", nil); !errors.Is(e, unix.ENODATA) && !errors.Is(e, unix.ENOTSUP) {
		return errV65ProbeExecutable
	}
	var magic [4]byte
	if _, e := src.ReadAt(magic[:], 0); e != nil || string(magic[:]) != "\x7fELF" {
		return errV65ProbeExecutable
	}
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(src, imageLimit+1))
	if err != nil || n != info.Size() || !bytes.Equal(t.digest, hash.Sum(nil)) {
		return errV65ProbeExecutable
	}
	return nil
}

var errV65ProbeOutput = errors.New("diagnostic tool output failed or exceeded limit")

type v65ToolOutput struct {
	buffer bytes.Buffer
	limit  int
}

func (w *v65ToolOutput) Write(p []byte) (int, error) {
	if len(p) > w.limit-w.buffer.Len() {
		return 0, errV65ProbeOutput
	}
	return w.buffer.Write(p)
}

func (t *v65ProbeExecutable) invoke(ctx context.Context, limit int, args ...string) ([]byte, error) {
	if ctx == nil || t.verify() != nil {
		return nil, errV65ProbeExecutable
	}
	cmd := exec.CommandContext(ctx, t.path, args...)
	cmd.Env = []string{"LC_ALL=C", "TZ=UTC"}
	cmd.Dir = "/"
	cmd.Stderr = io.Discard
	out := &v65ToolOutput{limit: limit}
	cmd.Stdout = out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		if e := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); e != nil && !errors.Is(e, syscall.ESRCH) {
			return e
		}
		return os.ErrProcessDone
	}
	cmd.WaitDelay = 300 * time.Millisecond
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errV65ProbeOutput
	}
	return out.buffer.Bytes(), nil
}
