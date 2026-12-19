package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type counters struct {
	at                  time.Time
	total, idle, rx, tx uint64
	mem, disk           float64
	network             bool
}

func readCounters(iface string) (c counters, err error) {
	c.at = time.Now()
	raw, err := os.ReadFile("/proc/stat")
	if err != nil {
		return c, err
	}
	fields := strings.Fields(strings.SplitN(string(raw), "\n", 2)[0])
	if len(fields) < 9 {
		return c, fmt.Errorf("missing CPU counters")
	}
	for i, s := range fields[1:9] {
		v, e := strconv.ParseUint(s, 10, 64)
		if e != nil {
			return c, e
		}
		c.total += v
		if i == 3 || i == 4 {
			c.idle += v
		}
	}
	raw, err = os.ReadFile("/proc/meminfo")
	if err != nil {
		return c, err
	}
	mem := map[string]float64{}
	for _, line := range strings.Split(string(raw), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		if f[0] == "MemTotal:" || f[0] == "MemAvailable:" {
			mem[f[0]], err = strconv.ParseFloat(f[1], 64)
			if err != nil {
				return c, err
			}
		}
	}
	if len(mem) < 2 || mem["MemTotal:"] <= 0 {
		return c, fmt.Errorf("missing RAM counters")
	}
	c.mem = 100 * (1 - mem["MemAvailable:"]/mem["MemTotal:"])
	var st syscall.Statfs_t
	if err = syscall.Statfs("/", &st); err != nil {
		return c, err
	}
	if st.Blocks == 0 {
		return c, fmt.Errorf("empty root filesystem")
	}
	c.disk = 100 * float64(st.Blocks-st.Bfree) / float64(st.Blocks)
	file, err := os.Open("/proc/net/dev")
	if err != nil {
		return c, err
	}
	defer file.Close()
	sc := bufio.NewScanner(file)
	for sc.Scan() {
		name, rest, ok := strings.Cut(sc.Text(), ":")
		name = strings.TrimSpace(name)
		if !ok || name == "lo" || (iface != "" && name != iface) {
			continue
		}
		f := strings.Fields(rest)
		if len(f) < 9 {
			continue
		}
		rx, e := strconv.ParseUint(f[0], 10, 64)
		if e != nil {
			return c, e
		}
		tx, e := strconv.ParseUint(f[8], 10, 64)
		if e != nil {
			return c, e
		}
		c.rx += rx
		c.tx += tx
		c.network = true
	}
	return c, sc.Err()
}
func metrics(a, b counters, minute bool) Values {
	v := Values{"mem": number(b.mem), "disk": number(b.disk)}
	seconds := b.at.Sub(a.at).Seconds()
	if seconds <= 0 || seconds > 90 {
		return v
	}
	if b.total > a.total && b.idle >= a.idle && b.idle-a.idle <= b.total-a.total {
		v["cpu"] = number(100 * (1 - float64(b.idle-a.idle)/float64(b.total-a.total)))
	}
	if a.network && b.network && b.rx >= a.rx && b.tx >= a.tx {
		rx, tx := float64(b.rx-a.rx), float64(b.tx-a.tx)
		v["rx"] = number(rx / seconds)
		v["tx"] = number(tx / seconds)
		if minute {
			v["rxBytes"] = number(rx)
			v["txBytes"] = number(tx)
		}
	}
	return v
}

func uptime() int64 {
	data, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0
	}
	sec, _ := strconv.ParseFloat(fields[0], 64)
	return int64(sec)
}

type HostInfo struct {
	Targets           map[string]string `json:",omitempty"`
	Arch, Kernel, CPU string
	Cores, TraceCount int
	RAM, Disk         uint64
}

func (i HostInfo) valid() bool {
	if len(i.Targets) > 12 {
		return false
	}
	for k, v := range i.Targets {
		if !validKey(k) || len(v) != 64 {
			return false
		}
	}
	return len(i.Arch) <= 32 && len(i.Kernel) <= 128 && len(i.CPU) <= 192 && i.TraceCount >= 0 && i.TraceCount <= 6 && i.Cores >= 0
}
func hostInfo(c Config) HostInfo {
	i := HostInfo{Arch: runtime.GOARCH, Cores: runtime.NumCPU(), TraceCount: len(c.Returns)}
	i.Targets = map[string]string{}
	for k, v := range c.Targets {
		i.Targets["tcp/"+k] = sum("tcp/" + v)
	}
	for k, v := range c.ICMP {
		i.Targets["icmp/"+k] = sum("icmp/" + v)
	}
	k, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	i.Kernel = strings.TrimSpace(string(k))
	data, _ := os.ReadFile("/proc/cpuinfo")
	for _, line := range strings.Split(string(data), "\n") {
		key, v, ok := strings.Cut(line, ":")
		if ok && strings.TrimSpace(key) == "model name" {
			i.CPU = strings.TrimSpace(v)
			break
		}
	}
	var si syscall.Sysinfo_t
	if syscall.Sysinfo(&si) == nil {
		i.RAM = si.Totalram * uint64(si.Unit)
	}
	var st syscall.Statfs_t
	if syscall.Statfs("/", &st) == nil {
		i.Disk = st.Blocks * uint64(st.Bsize)
	}
	return i
}

type Report struct {
	pending              Values
	pendingSince         int64
	Info                 HostInfo
	Unavailable          []string
	Trace                *Trace
	Uptime               int64 `json:"Uptime,omitempty"`
	At                   int64
	Live, Minute, Probes Values
}

func probe(ctx context.Context, targets map[string]string) Values {
	var mu sync.Mutex
	var wg sync.WaitGroup
	out := Values{}
	for name, addr := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			start := time.Now()
			dial := net.Dialer{Timeout: 2 * time.Second}
			conn, err := dial.DialContext(ctx, "tcp", addr)
			var v *float64
			if err == nil {
				v = number(float64(time.Since(start)) / 1e6)
				conn.Close()
			}
			mu.Lock()
			out["tcp/"+name] = v
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}
func collect(ctx context.Context, c Config, send func(Report) error) {
	info := hostInfo(c)
	worker := c.worker
	if worker == nil {
		worker = newWorker()
	}
	go worker.loop(ctx, c)
	var pending *Trace
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	var last, base counters
	var due int64
	for {
		cur, e := readCounters(c.Interface)
		if e != nil {
			log.Print(e)
		} else {
			if pending == nil {
				select {
				case item := <-worker.out:
					pending = &item
				default:
				}
			}
			if pending != nil && cur.at.Unix()-pending.At > 500 {
				pending = nil
			}
			rep := Report{Trace: pending, Info: info, Uptime: uptime(), At: cur.at.Unix(), Live: metrics(last, cur, false)}
			last = cur
			if due == 0 || rep.At >= due {
				if due != 0 {
					rep.Minute = metrics(base, cur, true)
				}
				base = cur
				if due == 0 {
					due = rep.At
				}
				for due <= rep.At {
					due += 60
				}
				rep.Probes, rep.Unavailable = allProbes(ctx, c)
			}
			if c.Endpoint == "" && cur.at.After(base.at) {
				rep.pending = metrics(base, cur, true)
				rep.pendingSince = base.at.Unix()
			}
			if err := send(rep); err != nil {
				log.Print("sample delivery or storage failed; check clock, configuration and local storage")
			} else {
				pending = nil
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func allProbes(ctx context.Context, c Config) (Values, []string) {
	var unavailable []string
	var mu sync.Mutex
	var wg sync.WaitGroup
	ic := Values{}
	for label, addr := range c.ICMP {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, e := echo(netip.MustParseAddr(addr).Unmap())
			mu.Lock()
			defer mu.Unlock()
			if e != nil {
				unavailable = append(unavailable, "icmp/"+label)
			} else {
				ic["icmp/"+label] = v
			}
		}()
	}
	result := probe(ctx, c.Targets)
	wg.Wait()
	for k, v := range ic {
		result[k] = v
	}
	return result, unavailable
}
