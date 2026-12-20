package main

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"sort"
	"strings"
	"syscall"
	"time"
)

type HealthSample struct {
	MS      *float64
	Failure string
}

type HealthMeasurement struct {
	Planned                                 int `json:",omitempty"`
	ID, Province, Carrier, Protocol, Family string
	Attempts                                []HealthSample
	Median                                  *float64
	Status                                  string
	Finished                                bool `json:",omitempty"`
	ValidSamples                            int  `json:",omitempty"`
}

type tcpDial func(context.Context, string, string) (net.Conn, error)

func measureHealthTCP(ctx context.Context, endpoint netip.AddrPort, dial tcpDial) HealthSample {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	start := time.Now()
	network := "tcp4"
	if endpoint.Addr().Is6() {
		network = "tcp6"
	}
	conn, e := dial(ctx, network, endpoint.String())
	if e == nil {
		conn.Close()
		return HealthSample{MS: number(float64(time.Since(start).Microseconds()) / 1000)}
	}
	var nerr net.Error
	switch {
	case errors.Is(e, context.Canceled):
		return HealthSample{Failure: "cancelled"}
	case errors.Is(e, context.DeadlineExceeded), errors.As(e, &nerr) && nerr.Timeout():
		return HealthSample{Failure: "timeout"}
	case errors.Is(e, syscall.ECONNREFUSED):
		return HealthSample{Failure: "refused"}
	case errors.Is(e, syscall.EPERM), errors.Is(e, syscall.EACCES):
		return HealthSample{Failure: "permission"}
	default:
		return HealthSample{Failure: "unavailable"}
	}
}

func (m HealthMeasurement) count() int {
	if m.Planned == 10 {
		return 10
	}
	return healthAttempts
}
func healthMeasurementFinished(m HealthMeasurement) bool {
	if len(m.Attempts) != m.count() {
		return false
	}
	for _, a := range m.Attempts {
		if a.Failure == "cancelled" {
			return false
		}
	}
	return true
}
func summarizeHealth(m *HealthMeasurement) {
	m.Median = nil
	var ok []float64
	for _, s := range m.Attempts {
		if s.MS != nil && *s.MS >= 0 {
			ok = append(ok, *s.MS)
		}
	}
	m.ValidSamples = len(ok)
	m.Finished = healthMeasurementFinished(*m)
	if len(ok) < m.count()/2+1 {
		m.Status = "insufficient"
		if len(ok) == 0 {
			m.Status = "failed"
		}
		return
	}
	sort.Float64s(ok)
	m.Median = number((ok[(len(ok)-1)/2] + ok[len(ok)/2]) / 2)
	m.Status = "success"
	if !m.Finished {
		m.Status = "running"
	}
}

type NetworkSettings struct {
	MTU                                           int `json:",omitempty"`
	Congestion, DefaultQueue, TCPReceive, TCPSend string
}

func readNetworkSettings() NetworkSettings {
	read := func(path string) string {
		f, e := os.Open(path)
		if e != nil {
			return ""
		}
		defer f.Close()
		var buf [128]byte
		n, _ := f.Read(buf[:])
		if n == len(buf) {
			return ""
		}
		return strings.Join(strings.Fields(string(buf[:n])), " ")
	}
	mtu := 0
	if n, e := net.Interfaces(); e == nil {
		for _, v := range n {
			if v.Flags&net.FlagUp != 0 && v.Flags&net.FlagLoopback == 0 && v.MTU > 0 && (mtu == 0 || v.MTU < mtu) {
				mtu = v.MTU
			}
		}
	}
	return NetworkSettings{MTU: mtu,
		Congestion:   read("/proc/sys/net/ipv4/tcp_congestion_control"),
		DefaultQueue: read("/proc/sys/net/core/default_qdisc"),
		TCPReceive:   read("/proc/sys/net/ipv4/tcp_rmem"),
		TCPSend:      read("/proc/sys/net/ipv4/tcp_wmem"),
	}
}

// Only configuration can add a destination. Requests pick identifiers, and
// national mode derives its set from the selected catalog and checks its cap.
func (c HealthCatalog) selectTargets(mode, family, protocol string, ids []string) ([]HealthTarget, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	if (family != "IPv4" && family != "IPv6") || (protocol != "tcp" && protocol != "icmp") || len(ids) > 93 {
		return nil, errors.New("invalid measurement options")
	}
	if mode != "national" && mode != "custom" {
		return nil, errors.New("invalid measurement mode")
	}
	if mode == "national" && len(ids) > 0 || mode == "custom" && len(ids) == 0 {
		return nil, errors.New("invalid target selection")
	}
	wanted := map[string]bool{}
	for _, id := range ids {
		if wanted[id] {
			return nil, errors.New("duplicate requested target")
		}
		wanted[id] = true
	}
	result := make([]HealthTarget, 0, 93)
	for _, t := range c.Targets {
		if t.Family != family || t.Protocol != protocol {
			continue
		}
		if mode == "national" && t.Province != "" || mode == "custom" && wanted[t.ID] {
			result = append(result, t)
			delete(wanted, t.ID)
		}
	}
	if len(wanted) > 0 || len(result) > 93 {
		return nil, errors.New("unapproved target selection")
	}
	return result, nil
}
