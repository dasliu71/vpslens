//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Installed independently of VPSLens. The digest and version supplied by the
// local operator must be checked against provenance BEFORE selecting the tool.
// Source verification or license consent is never inferred from a filename.
type v65IPerfTool struct {
	path    string
	digest  []byte
	version string
}

var errV65IPerfTool = errors.New("approved iperf3 executable unavailable or mismatched")
var errV65IPerfOutput = errors.New("iperf3 did not produce a bounded result")

func newV65IPerfTool(ctx context.Context, path, digest, version string) (*v65IPerfTool, error) {
	if ctx == nil || os.Geteuid() == 0 || !filepath.IsAbs(path) || len(version) == 0 || len(version) > 32 ||
		strings.Trim(version, "0123456789.") != "" || len(digest) != 64 {
		return nil, errV65IPerfTool
	}
	expected, err := hex.DecodeString(digest)
	if err != nil {
		return nil, errV65IPerfTool
	}
	tool := &v65IPerfTool{path: path, digest: expected, version: version}
	short, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	data, err := tool.invoke(short, 4096, "--version")
	if err != nil || len(strings.Fields(string(data))) < 2 || strings.Fields(string(data))[0] != "iperf" || strings.Fields(string(data))[1] != version {
		return nil, errV65IPerfTool
	}
	return tool, nil
}

// The local tool directory is part of the trusted installation. Refuse links,
// writable shared paths (other than a sticky ancestor), elevated bits/caps,
// and non-regular files; recheck the digest immediately before every use.
func (t *v65IPerfTool) verify() error {
	if t == nil || os.Geteuid() == 0 || t.path == "" || filepath.Clean(t.path) != t.path {
		return errV65IPerfTool
	}
	real, err := filepath.EvalSymlinks(t.path)
	if err != nil || real != t.path {
		return errV65IPerfTool
	}
	for dir := filepath.Dir(t.path); ; dir = filepath.Dir(dir) {
		info, e := os.Stat(dir)
		if e != nil || !info.IsDir() || info.Mode().Perm()&022 != 0 && info.Mode()&os.ModeSticky == 0 {
			return errV65IPerfTool
		}
		if dir == "/" {
			break
		}
	}
	src, err := os.Open(t.path)
	if err != nil {
		return errV65IPerfTool
	}
	defer src.Close()
	info, err := src.Stat()
	const imageLimit = 32 << 20
	if err != nil || !info.Mode().IsRegular() || info.Size() < 4 || info.Size() > imageLimit ||
		info.Mode()&0111 == 0 || info.Mode()&022 != 0 || info.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0 {
		return errV65IPerfTool
	}
	if _, e := unix.Fgetxattr(int(src.Fd()), "security.capability", nil); !errors.Is(e, unix.ENODATA) && !errors.Is(e, unix.ENOTSUP) {
		return errV65IPerfTool
	}
	var magic [4]byte
	if _, e := src.ReadAt(magic[:], 0); e != nil || string(magic[:]) != "\x7fELF" {
		return errV65IPerfTool
	}
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(src, imageLimit+1))
	if err != nil || n != info.Size() || !bytes.Equal(t.digest, hash.Sum(nil)) {
		return errV65IPerfTool
	}
	return nil
}

type v65ToolOutput struct {
	buffer bytes.Buffer
	limit  int
}

func (w *v65ToolOutput) Write(p []byte) (int, error) {
	if len(p) > w.limit-w.buffer.Len() {
		return 0, errV65IPerfOutput
	}
	return w.buffer.Write(p)
}

func (t *v65IPerfTool) invoke(ctx context.Context, limit int, args ...string) ([]byte, error) {
	if ctx == nil || t.verify() != nil {
		return nil, errV65IPerfTool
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
		if reported := v65IPerfReportedError(out.buffer.Bytes()); reported != nil {
			return nil, reported
		}
		return nil, errV65IPerfOutput
	}
	return out.buffer.Bytes(), nil
}
