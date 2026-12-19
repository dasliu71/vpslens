package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"
)

// Check inspects the local environment without creating files, binding
// sockets, contacting other hosts or displaying network addresses.
func check() error {
	fmt.Printf("VPSLens %s · %s/%s\n", version, runtime.GOOS, runtime.GOARCH)
	for _, path := range []string{"/run/systemd/system", "/usr/bin/systemctl", "/usr/local/bin/vpslens", "/etc/vpslens/config.json", "/etc/systemd/system/vpslens.service", "/var/lib/vpslens"} {
		_, e := os.Lstat(path)
		state := "存在"
		if os.IsNotExist(e) {
			state = "不存在"
		} else if e != nil {
			state = "无法检查"
		}
		fmt.Println(path, state)
	}
	if b, e := os.ReadFile("/proc/sys/net/ipv4/ping_group_range"); e == nil {
		fmt.Println("Linux ping_group_range", strings.TrimSpace(string(b)))
	}
	raw, e := os.ReadFile("/proc/net/dev")
	if e != nil {
		return e
	}
	fmt.Println("非回环接口（以 /proc/net/dev 为准）")
	found := false
	for _, line := range strings.Split(string(raw), "\n") {
		name, _, ok := strings.Cut(line, ":")
		name = strings.TrimSpace(name)
		if ok && name != "" && name != "lo" {
			fmt.Println(" ", name)
			found = true
		}
	}
	if !found {
		fmt.Println("  暂无")
	}
	a, e := readCounters("")
	if e != nil {
		return e
	}
	time.Sleep(time.Second)
	b, e := readCounters("")
	if e != nil {
		return e
	}
	v := metrics(a, b, false)
	for _, key := range []string{"cpu", "mem", "disk", "rx", "tx"} {
		unit := "%"
		if key == "rx" || key == "tx" {
			unit = " B/s"
		}
		if v[key] != nil {
			fmt.Printf("%s %.2f%s\n", key, *v[key], unit)
		} else {
			fmt.Println(key, "暂无数据")
		}
	}
	fmt.Println("此检查未测试监听端口。安装程序会单独检查 127.0.0.1:18765。")
	return nil
}
