package main

import (
	_ "embed"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

//go:embed vpslens.service
var unit []byte

// Keep real credentials and local JSON files out of every build.
var initial = []byte(`{
  "Name": "Local",
  "Interface": "",
  "Targets": {},
  "ICMP": {},
  "Returns": {},
  "Plans": {},
  "PanelOrigin": "",
  "HourlyMiB": 128,
  "AlertPercent": 90,
  "Agents": {},
  "HealthCatalog": {
    "Version": "empty-1",
    "Targets": []
  }
}
`)

func install() error {
	if os.Geteuid() != 0 {
		return errors.New("install requires root")
	}
	if _, e := os.Stat("/run/systemd/system"); e != nil {
		return errors.New("systemd required")
	}
	ln, e := net.Listen("tcp4", "127.0.0.1:18765")
	if e != nil {
		return e
	}
	ln.Close()
	bin, e := os.ReadFile("/proc/self/exe")
	if e != nil {
		return e
	}
	items := []struct {
		path     string
		contents []byte
		mode     os.FileMode
	}{
		{"/usr/local/bin/vpslens", bin, 0755},
		{"/etc/vpslens/config.json", initial, 0600},
		{"/etc/systemd/system/vpslens.service", unit, 0644},
	}
	for _, f := range items {
		if _, e := os.Lstat(f.path); !os.IsNotExist(e) {
			return fmt.Errorf("refusing to overwrite %s", f.path)
		}
	}
	if _, e := os.Lstat("/var/lib/vpslens"); !os.IsNotExist(e) {
		return errors.New("existing StateDirectory, review before installation")
	}
	oldMask := syscall.Umask(0022)
	defer syscall.Umask(oldMask)
	var created []string
	rollback := func() {
		for _, p := range created {
			os.Remove(p)
		}
	}
	for _, f := range items {
		if e = os.MkdirAll(filepath.Dir(f.path), 0755); e != nil {
			rollback()
			return e
		}
		dest, err := os.OpenFile(f.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, f.mode)
		if err != nil {
			rollback()
			return err
		}
		created = append(created, f.path)
		_, err = dest.Write(f.contents)
		closeErr := dest.Close()
		if err != nil || closeErr != nil {
			rollback()
			return errors.New("cannot write installation files")
		}
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", "--now", "vpslens.service"}, {"is-active", "--quiet", "vpslens.service"}} {
		cmd := exec.Command("/usr/bin/systemctl", args...)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if e = cmd.Run(); e != nil {
			return fmt.Errorf("files installed, verify vpslens.service: %w", e)
		}
	}
	fmt.Println("VPSLens http://127.0.0.1:18765 · local key /var/lib/vpslens/vpslens.db.key")
	return nil
}
