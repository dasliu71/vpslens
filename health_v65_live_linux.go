//go:build linux

package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

type v65LiveConfig struct {
	RetryContinuation                                        *v65RetryContinuation `json:",omitempty"`
	Entrances                                                []EntranceRecord
	Approval                                                 v65Approval
	RouteTool                                                v65NextTraceInstall
	RouteEngine                                              string
	IPerfPath, IPerfSHA256, IPerfVersion, IPerfProvenanceURL string
	Bandwidth                                                []v65IPerfSite
	MinSampleBytes, MaxLegPayload                            uint64
	MinSeconds, TimeoutSeconds                               uint16
}

func v65OpenLiveConfig(path string) (v65LiveConfig, error) {
	var out v65LiveConfig
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return out, errV65Approval
	}
	fd, e := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if e != nil {
		return out, errV65Approval
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&022 != 0 || info.Size() > v65ApprovalLimit {
		return out, errV65Approval
	}
	l := &io.LimitedReader{R: f, N: v65ApprovalLimit + 1}
	if decode(l, &out) != nil || l.N <= 0 || !out.Approval.valid(time.Now()) || !v65EvidenceReference(out.IPerfProvenanceURL) {
		return v65LiveConfig{}, errV65Approval
	}
	return out, nil
}

// Loading a plan does not send probes. UDP connect selects local routing
// state without transmitting a datagram. Refuse any target whose selected
// IPv4 source does not belong to the approved accounting interface.
func v65CheckEgress(a v65Approval) error {
	iface, e := v65MeterInterface(a.EgressInterface)
	if e != nil || !v65MeterInterfaceUp(iface) {
		return errV65Approval
	}
	addresses, e := iface.Addrs()
	if e != nil {
		addr, err := v65InterfaceIPv4(iface.Name)
		if err != nil {
			return errV65Approval
		}
		addresses = []net.Addr{&net.IPNet{IP: addr, Mask: net.CIDRMask(32, 32)}}
	}
	var locals []netip.Addr
	for _, addr := range addresses {
		p, e := netip.ParsePrefix(addr.String())
		if e == nil && p.Addr().Is4() {
			locals = append(locals, p.Addr())
		}
	}
	if len(locals) == 0 {
		return errV65Approval
	}
	targets := append(slices.Clone(a.Measurements), a.PacketEcho)
	for _, t := range a.Measurements {
		if t.BackupPort != 0 {
			t.Port = t.BackupPort
			targets = append(targets, t)
		}
	}
	for _, t := range targets {
		dest := net.UDPAddrFromAddrPort(netip.AddrPortFrom(t.Address, t.Port))
		conn, e := net.DialUDP("udp4", nil, dest)
		if e != nil {
			return errV65Approval
		}
		local, ok := conn.LocalAddr().(*net.UDPAddr)
		_ = conn.Close()
		if !ok || !slices.Contains(locals, local.AddrPort().Addr().Unmap()) {
			return errV65Approval
		}
	}
	return nil
}

func v65ConfiguredRoute(cfg v65LiveConfig) (v65RouteAdapter, string, error) {
	targets, priority := cfg.Approval.plan().Targets, cfg.Approval.PriorityProvince
	switch cfg.RouteEngine {
	case v65NativeEngine:
		// Do not silently discard a conflicting operator-specified tool.
		if cfg.RouteTool != (v65NextTraceInstall{}) {
			return nil, "", errV65TraceFile
		}
		runner, e := newV65NativeRoutes(targets, priority)
		return runner, v65NativeEngine, e
	case "":
		runner, e := newV65NextTraceRunner(cfg.RouteTool, targets, priority)
		return runner, "nexttrace:" + cfg.RouteTool.SourceCommit, e
	default:
		return nil, "", errV65TraceFile
	}
}

func v65PrepareLive(ctx context.Context, c v65LiveConfig) (v65Workflow, error) {
	var zero v65Workflow
	a := c.Approval
	if !a.valid(time.Now()) || !v65ConfirmEntranceRecords(c.Entrances) {
		return zero, errV65Approval
	}
	meter, e := v65InterfaceMeter(a.EgressInterface)
	if e != nil {
		return zero, e
	}
	plan := a.plan()
	route, routeRevision, e := v65ConfiguredRoute(c)
	if e != nil {
		return zero, e
	}
	if e = v65CheckEgress(a); e != nil {
		return zero, e
	}
	speed, e := newV65IPerfTool(ctx, c.IPerfPath, c.IPerfSHA256, c.IPerfVersion)
	if e != nil {
		return zero, e
	}
	if len(c.Bandwidth) > 22 {
		return zero, errV65Approval
	}
	sites := make(map[string]v65IPerfSite, len(c.Bandwidth))
	for _, band := range c.Bandwidth {
		if _, ok := sites[band.ID]; ok || band.ID == "" {
			return zero, errV65Approval
		}
		sites[band.ID] = band
	}
	limits := v65TransferLimits{MinPayload: c.MinSampleBytes, MaxPayload: c.MaxLegPayload,
		MinDuration: time.Duration(c.MinSeconds) * time.Second, Timeout: time.Duration(c.TimeoutSeconds) * time.Second}
	w := v65Workflow{
		plan: plan, priority: a.PriorityProvince, reserve: a.StopReserve, meter: meter, routes: route, routeRevision: routeRevision, entrances: slices.Clone(c.Entrances), warning: v65LogBudgetWarning,
		speed: &v65IPerfAdapter{Tool: speed, Sites: sites, Meter: meter}, limits: limits, latencySpacing: 75 * time.Millisecond,
		basic: func(context.Context) (NetworkSettings, error) {
			local := readNetworkSettings()
			i, e := v65MeterInterface(a.EgressInterface)
			if e != nil {
				return NetworkSettings{}, e
			}
			local.MTU = i.MTU
			return local, nil
		},
		packet: func(ctx context.Context) (v65PacketEvidence, error) { return v65WANPacket(ctx, a.PacketEcho.target()) },
	}
	if _, e = w.prepare(); e != nil {
		return zero, e
	}
	return w, nil
}

func v65MakeOptionalPanel(ctx context.Context, db *sql.DB, path string) (*v65Panel, error) {
	if path == "" {
		// A stock installation should not create these tables just to
		// report an unavailable feature. A host with history can still
		// open it after the operator removes the admission document.
		var exists int
		e := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='health_full_runs')`).Scan(&exists)
		if e != nil || exists == 0 {
			return nil, e
		}
	}
	st := v65JobStore{db}
	if e := st.initialize(); e != nil {
		return nil, e
	}
	if e := st.recover(time.Now()); e != nil {
		return nil, e
	}
	history := &v65Panel{store: st, unavailable: "approval-unavailable"}
	cfg, e := v65OpenLiveConfig(path)
	if e != nil || cfg.RetryContinuation != nil {
		return history, nil
	}
	workflow, e := v65PrepareLive(ctx, cfg)
	if e != nil {
		history.unavailable = "executor-unavailable"
		return history, nil
	}
	receipt := v65ReceiptKey(cfg.Approval)
	var budget v65ManualBudget
	if cfg.Approval.Schema == 2 {
		budget = v65ManualBudget{cfg.Approval.BidirectionalLimit, cfg.Approval.ManualDailyLimit}
		receipt = ""
	}
	return &v65Panel{store: st, worker: &v65JobWorker{manual: budget, store: st, receipt: receipt, measurementScope: v65LocalMeterScope(), fingerprint: v65LiveFingerprint(cfg, workflow)}, lifetime: ctx, budget: cfg.Approval.BidirectionalLimit,
		checkReady: func() bool { return cfg.Approval.valid(time.Now()) && (receipt == "" || st.receiptUnused(receipt)) },
		prepare: func() ([5]v65JobStage, error) {
			var no [5]v65JobStage
			if !cfg.Approval.valid(time.Now()) {
				return no, errV65Approval
			}
			if workflow.speed.(*v65IPerfAdapter).Tool.verify() != nil {
				return no, errV65IPerfTool
			}
			if cfg.RouteEngine != v65NativeEngine {
				if e := v65RouteSocketPreflight(); e != nil {
					return no, e
				}
			}
			if e := v65CheckEgress(cfg.Approval); e != nil {
				return no, e
			}
			return workflow.prepare()
		},
	}, nil
}

func v65LiveFingerprint(cfg v65LiveConfig, workflow v65Workflow) string {
	// Ordering determines which stations are reserves, and affects comparisons.
	var order []string
	for _, target := range workflow.plan.Targets {
		if target.Kind == "domestic" || target.Kind == "international" {
			order = append(order, target.ID+"@"+strconv.Itoa(int(target.BackupPort)))
		}
	}
	return v65PlanFingerprint(cfg.Approval.PriorityProvince, workflow.plan.Targets,
		[]string{"ordered-standby-v1:" + strings.Join(order, ","), "IPv4", "tcp-connect-20x75ms", workflow.routeRevision, "iperf3:" + cfg.IPerfVersion, "domestic-optional:" + strconv.FormatBool(cfg.Approval.DomesticOptional),
			strconv.FormatUint(cfg.MinSampleBytes, 10), strconv.FormatUint(cfg.MaxLegPayload, 10), strconv.Itoa(int(cfg.MinSeconds)), strconv.Itoa(int(cfg.TimeoutSeconds))})
}

func v65ValidateLocalConfig(ctx context.Context, path string, strict bool) error {
	if ctx == nil {
		return errors.New("invalid preflight context")
	}
	cfg, e := v65OpenLiveConfig(path)
	if e != nil {
		return e
	}
	if strict {
		if e = v65StrictInventory(cfg.Approval); e != nil {
			return e
		}
	}
	_, e = v65PrepareLive(ctx, cfg)
	return e
}

func v65ConfirmEntranceRecords(records []EntranceRecord) bool {
	if len(records) > 512 {
		return false
	}
	for _, r := range records {
		if !r.Prefix.IsValid() || !publicIP(r.Prefix.Addr()) || r.Prefix != r.Prefix.Masked() ||
			r.Prefix.Bits() < 24 || r.Prefix.Addr().Is6() && r.Prefix.Bits() < 48 ||
			routeNetwork(r.Network) == "" || !label.MatchString(r.Location) || !label.MatchString(r.Source) || !label.MatchString(r.Revision) {
			return false
		}
	}
	return true
}

func v65LocalMeterScope() string {
	value, e := os.ReadFile("/etc/machine-id")
	if e != nil {
		return ""
	}
	machine := strings.TrimSpace(string(value))
	if _, e = hex.DecodeString(machine); e != nil || len(machine) != 32 {
		return ""
	}
	sum := sha256.Sum256([]byte(machine))
	return hex.EncodeToString(sum[:])
}

func v65StrictInventory(a v65Approval) error {
	p := a.plan()
	p.DomesticOptional = false
	gaps := p.readiness(a.PriorityProvince)
	if len(gaps) > 0 {
		return errors.New("incomplete coverage: " + strings.Join(gaps, ", "))
	}
	return nil
}
