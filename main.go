package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed web/dist
var assets embed.FS

const version = "6.6.0"

type Config struct {
	fullHealthPolicy      string
	EnableHealthAgent     bool
	EnableFullHealthAgent bool
	QualitySnapshot       string
	Options
	worker          *routeWorker
	Plans           map[string]Plan
	Name            string
	Interface       string
	Targets         map[string]string
	HealthCatalog   *HealthCatalog
	EntranceRecords []EntranceRecord
	HealthServices  *HealthServices
	Agents          map[string]string
	Endpoint        string
	Token           string
}

var label = regexp.MustCompile(`^[\p{L}\p{N}_. -]{1,40}$`)

func validKey(k string) bool {
	typ, name, ok := strings.Cut(k, "/")
	return ok && (typ == "tcp" || typ == "icmp") && label.MatchString(name)
}
func (c Config) validate() error {
	if c.QualitySnapshot != "" && (c.Endpoint != "" || !filepath.IsAbs(c.QualitySnapshot)) {
		return errors.New("QualitySnapshot requires an absolute local panel path")
	}
	if c.EnableFullHealthAgent && c.Endpoint == "" {
		return errors.New("full health agent requires agent mode")
	}
	if c.HealthServices != nil {
		if e := c.HealthServices.validate(); e != nil {
			return e
		}
	}
	if len(c.EntranceRecords) > 512 {
		return errors.New("too many entrance records")
	}
	for _, v := range c.EntranceRecords {
		if !v.Prefix.IsValid() || !v.Prefix.Addr().IsGlobalUnicast() || v.Prefix != v.Prefix.Masked() ||
			v.Prefix.Bits() < 24 || v.Prefix.Addr().Is6() && v.Prefix.Bits() < 48 ||
			routeNetwork(v.Network) == "" || !label.MatchString(v.Location) || !label.MatchString(v.Source) || !label.MatchString(v.Revision) {
			return errors.New("invalid entrance evidence record")
		}
	}
	if c.HealthCatalog != nil {
		if e := c.HealthCatalog.validate(); e != nil {
			return e
		}
	}
	if e := c.optionsCheck(); e != nil {
		return e
	}
	if !label.MatchString(c.Name) || len(c.Targets) > 12 {
		return errors.New("invalid name or target count")
	}
	for k, addr := range c.Targets {
		if !label.MatchString(k) {
			return errors.New("invalid probe label")
		}
		if host, port, e := net.SplitHostPort(addr); e != nil || host == "" || port == "" {
			return errors.New("expected host:port")
		}
	}
	if c.Endpoint != "" {
		u, e := url.Parse(c.Endpoint)
		if e != nil || u.Host == "" || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "/api/report" || len(c.Token) < 32 || len(c.Agents) != 0 {
			return errors.New("agent requires https://host/api/report and a token of at least 32 characters")
		}
	} else if c.Token != "" {
		return errors.New("agent requires an endpoint")
	}
	for id, p := range c.Plans {
		if _, ok := c.Agents[id]; !ok && id != c.Name {
			return errors.New("unknown plan node")
		}
		if err := p.validate(); err != nil {
			return err
		}
	}
	tokens := map[string]bool{}
	for id, key := range c.Agents {
		if id == c.Name || !label.MatchString(id) || len(key) < 32 || tokens[key] {
			return errors.New("invalid agent name or non-unique/short token")
		}
		tokens[key] = true
	}
	return nil
}

type Node struct {
	FullMode                 string `json:",omitempty"`
	Usage                    *Usage `json:",omitempty"`
	Bandwidth, Role, Country string
	AutoRenew                bool
	pending                  Values
	pendingSince, committed  int64
	Name                     string
	At, Checked, Uptime      int64
	Live, Probes             Values
	Online                   bool
	Unavailable              []string
	Info                     HostInfo
	Tracing                  bool
	CanTrace                 bool
	Price, Region            string
}
type server struct {
	bridge                fullBridge
	agentHealth           agentHealthControl
	health                healthControl
	fullHealth            *v65Panel
	usageCache            Usage
	usageEnd, usageCommit int64
	control
	db    *sql.DB
	cfg   Config
	mu    sync.Mutex
	nodes map[string]Node
}

func newServer(db *sql.DB, c Config) *server {
	s := &server{control: control{ctx: newWorker(), pending: map[string]bool{}}, db: db, cfg: c, nodes: map[string]Node{}}
	for id := range c.Agents {
		s.nodes[id] = Node{Name: id}
	}
	s.nodes[c.Name] = Node{Name: c.Name}
	return s
}
func validateReport(r Report, now int64) bool {
	if r.Trace != nil && !r.Trace.valid(now) || len(r.Unavailable) > 12 || !r.Info.valid() {
		return false
	}
	for _, k := range r.Unavailable {
		if !validKey(k) {
			return false
		}
	}
	if r.Uptime < 0 || r.At < now-30 || r.At > now+10 || len(r.Live) == 0 || len(r.Probes) > 12 {
		return false
	}
	for i, m := range []Values{r.Live, r.Minute, r.Probes} {
		for k, v := range m {
			if i == 2 {
				if !validKey(k) || (v != nil && (*v < 0 || *v > 10000)) {
					return false
				}
				continue
			}
			if v == nil || *v < 0 || *v > 1e16 {
				return false
			}
			switch k {
			case "mem", "cpu", "disk":
				if *v > 100 {
					return false
				}
			case "rx", "tx":
			case "rxBytes", "txBytes":
				if i != 1 {
					return false
				}
			default:
				return false
			}
		}
	}
	return true
}
func (s *server) accept(id string, r Report) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.nodes[id]
	if !ok || r.At <= n.At {
		return errors.New("unknown node or stale report")
	}
	batch := Values{}
	for k, v := range r.Minute {
		batch[k] = v
	}
	if r.Trace != nil {
		if e := s.saveTrace(id, *r.Trace); e != nil {
			return e
		}
	}
	if len(r.Probes) > 0 || len(r.Unavailable) > 0 {
		n.Unavailable = r.Unavailable
		for k, v := range r.Probes {
			batch[k] = v
		}
		n.Checked = r.At
		n.Probes = r.Probes
	}
	if len(batch) > 0 {
		if e := save(s.db, id, r.At, batch); e != nil {
			return e
		}
	}
	n.pending, n.pendingSince = r.pending, r.pendingSince
	if len(r.Minute) > 0 {
		n.committed = r.At
	}
	if id != s.cfg.Name && n.Info.TraceCount == 0 && r.Info.TraceCount > 0 && r.Trace == nil {
		var seen int
		if s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM traces WHERE node=?)", id).Scan(&seen) == nil && seen == 0 {
			s.guard.Lock()
			s.pending[id] = true
			s.guard.Unlock()
		}
	}
	n.Info = r.Info
	n.Uptime = r.Uptime
	n.Live = r.Live
	n.At = r.At
	s.nodes[id] = n
	return nil
}
func (s *server) list(now int64) []Node {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Node{}
	for _, n := range s.nodes {
		n.Online = n.At != 0 && now-n.At <= 20
		n.CanTrace = n.Info.TraceCount > 0
		n.FullMode = "remote"
		if n.Name == s.cfg.Name {
			n.FullMode = "hub"
		}
		n.Tracing = n.Name == s.cfg.Name && (s.ctx.running.Load() || len(s.ctx.out) > 0)
		n.Price = s.cfg.Plans[n.Name].Price
		plan := s.cfg.Plans[n.Name]
		n.Region, n.Bandwidth, n.Role, n.Country, n.AutoRenew = plan.Region, plan.Bandwidth, plan.Role, plan.Country, plan.AutoRenew
		if n.Name == s.cfg.Name {
			if u, e := s.liveUsage(n, now); e == nil {
				n.Usage = &u
			}
		}
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool {
		if i == j {
			return false
		}
		if out[i].Name == s.cfg.Name {
			return true
		}
		if out[j].Name == s.cfg.Name {
			return false
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Replace endpoint fingerprints with response-local equality groups.
// Configuration order does not affect comparisons within a response.
func publicNodes(nodes []Node) []Node {
	groups := map[string]string{}
	for i := range nodes {
		safe := map[string]string{}
		for name, key := range nodes[i].Info.Targets {
			if _, ok := groups[key]; !ok {
				groups[key] = fmt.Sprint(len(groups) + 1)
			}
			safe[name] = groups[key]
		}
		nodes[i].Info.Targets = safe
	}
	return nodes
}
func jsonOut(w http.ResponseWriter, obj any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(obj)
}
func decode(rd io.Reader, v any) error {
	d := json.NewDecoder(rd)
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return e
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("unexpected trailing data")
	}
	return nil
}
func (s *server) report(w http.ResponseWriter, r *http.Request) {
	id := r.Header.Get("X-Node")
	id, err := url.PathUnescape(id)
	token, ok := s.cfg.Agents[id]
	if err != nil || !ok || subtle.ConstantTimeCompare([]byte("Bearer "+token), []byte(r.Header.Get("Authorization"))) != 1 {
		w.WriteHeader(401)
		return
	}
	var rep Report
	if decode(http.MaxBytesReader(w, r.Body, 16384), &rep) != nil || !validateReport(rep, time.Now().Unix()) {
		w.WriteHeader(400)
		return
	}
	if e := s.accept(id, rep); e != nil {
		log.Print(e)
		w.WriteHeader(409)
		return
	}
	s.guard.Lock()
	if s.pending[id] {
		w.Header().Set("X-VPSLens-Refresh", "1")
		delete(s.pending, id)
	}
	s.guard.Unlock()
	w.WriteHeader(204)
}
func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/report", s.report)
	mux.HandleFunc("POST /api/health-agent", s.healthAgentAPI)
	mux.HandleFunc("POST /api/full-agent", s.exchangeFull)
	mux.HandleFunc("GET /api/remote-full", s.remoteFull)
	mux.HandleFunc("GET /api/quality-snapshot", s.qualitySnapshotAPI)
	mux.HandleFunc("POST /api/remote-full", s.remoteFull)
	mux.HandleFunc("POST /api/login", s.account)
	mux.HandleFunc("POST /api/logout", s.account)
	mux.HandleFunc("GET /api/events", s.events)
	mux.HandleFunc("GET /api/compare", s.compareAPI)
	mux.HandleFunc("GET /api/routes", s.routeAPI)
	mux.HandleFunc("POST /api/routes", s.routeAPI)
	mux.HandleFunc("GET /api/overview", s.home)
	mux.HandleFunc("GET /api/health", s.healthAPI)
	mux.HandleFunc("POST /api/health", s.healthAPI)
	mux.HandleFunc("GET /api/health/full", s.v65FullHealthAPI)
	mux.HandleFunc("POST /api/health/full", s.v65FullHealthAPI)
	mux.HandleFunc("POST /api/calibrate", s.calibrate)
	mux.HandleFunc("GET /api/live", func(w http.ResponseWriter, r *http.Request) { jsonOut(w, publicNodes(s.list(time.Now().Unix()))) })
	mux.HandleFunc("GET /api/history", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		k, id := q.Get("metric"), q.Get("node")
		s.mu.Lock()
		_, ok := s.nodes[id]
		s.mu.Unlock()
		if !ok || (!validKey(k) && k != "cpu" && k != "mem" && k != "disk" && k != "rx" && k != "tx") {
			w.WriteHeader(400)
			return
		}
		h, e := history(s.db, id, k, q.Get("range"), time.Now().Unix())
		if e != nil {
			log.Print(e)
			w.WriteHeader(400)
			return
		}
		jsonOut(w, h)
	})
	root, _ := fs.Sub(assets, "web/dist")
	mux.Handle("GET /", http.FileServer(http.FS(root)))
	return s.gate(mux)
}
func sender(ctx context.Context, c Config, transport http.RoundTripper) func(Report) error {
	client := http.Client{Transport: transport, Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return func(r Report) error {
		data, e := json.Marshal(r)
		if e != nil {
			return e
		}
		req, e := http.NewRequestWithContext(ctx, "POST", c.Endpoint, bytes.NewReader(data))
		if e != nil {
			return e
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Node", url.PathEscape(c.Name))
		req.Header.Set("Authorization", "Bearer "+c.Token)
		resp, e := client.Do(req)
		if e != nil {
			return e
		}
		defer resp.Body.Close()
		if resp.StatusCode != 204 {
			return fmt.Errorf("report status %d", resp.StatusCode)
		}
		if c.worker != nil && resp.Header.Get("X-VPSLens-Refresh") == "1" {
			c.worker.trigger()
		}
		return nil
	}
}
func run(ctx context.Context, c Config, path string, port int) error {
	if e := c.validate(); e != nil {
		return e
	}
	if c.Endpoint != "" {
		c.worker = newWorker()
		agentCtx, cancel := context.WithCancel(ctx)
		agentDone := make(chan struct{})
		fullDone := make(chan struct{})
		go func() { defer close(fullDone); remoteExecutor(agentCtx, c, path) }()
		go func() { defer close(agentDone); agentHealthLoop(agentCtx, c, c.worker) }()
		collect(ctx, c, sender(ctx, c, nil))
		cancel()
		<-agentDone
		<-fullDone
		return nil
	}
	if port < 1024 || port > 65535 {
		return errors.New("expected unprivileged port")
	}
	ln, e := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if e != nil {
		return e
	}
	defer ln.Close()
	db, e := openDB(path)
	if e != nil {
		return e
	}
	defer db.Close()
	s := newServer(db, c)
	s.admin, e = keyFile(path + ".key")
	if e != nil {
		return e
	}
	c.worker = s.ctx
	log.Print("Local access key file: ", path+".key")
	h := http.Server{Handler: s.handler(), ReadTimeout: 25 * time.Second, WriteTimeout: 50 * time.Second, IdleTimeout: 35 * time.Second, MaxHeaderBytes: 8192}
	ctx, cancel := context.WithCancel(ctx)
	s.fullHealth, e = v65MakeOptionalPanel(ctx, db, c.fullHealthPolicy)
	if e != nil && c.fullHealthPolicy != "" {
		// Full-health reporting is optional; its storage must not
		// interrupt basic monitoring.
		log.Print("Full health report storage unavailable")
	}
	if s.fullHealth != nil && s.fullHealth.worker != nil {
		s.fullHealth.worker.admit = func() (func(), error) {
			return v65AdmitAgainstScheduled(s.ctx, len(c.Returns) != 0, time.Now())
		}
	}
	s.firstRoutes()
	for id := range c.Agents {
		if e := interruptHealth(db, id); e != nil {
			cancel()
			return e
		}
	}
	if e := interruptHealth(db, c.Name); e != nil {
		cancel()
		return e
	}
	s.health.ctx = ctx
	var wg sync.WaitGroup
	defer func() {
		cancel()
		if s.fullHealth != nil {
			wait, done := context.WithTimeout(context.Background(), 3*time.Second)
			defer done()
			_ = s.fullHealth.worker.shutdown(wait)
		}
		wg.Wait()
		s.health.wait.Wait()
	}()
	wg.Add(4)
	go func() { defer wg.Done(); s.healthReconcile(ctx) }()
	go func() { defer wg.Done(); s.watch(ctx) }()
	go func() { defer wg.Done(); collect(ctx, c, func(r Report) error { return s.accept(c.Name, r) }) }()
	go func() {
		defer wg.Done()
		tick := time.NewTicker(time.Hour)
		defer tick.Stop()
		for {
			if err := expire(db, time.Now()); err != nil {
				log.Print(err)
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	done := make(chan error, 1)
	go func() { done <- h.Serve(ln) }()
	log.Printf("VPSLens %s http://%s", version, ln.Addr())
	select {
	case e := <-done:
		return e
	case <-ctx.Done():
		stop, finish := context.WithTimeout(context.Background(), 5*time.Second)
		defer finish()
		return h.Shutdown(stop)
	}
}

// Allow a root/operator-created companion policy alongside the selected local
// config without modifying the service unit, its privileges or the main JSON.
// Nothing is auto-enabled when there is no explicit config file or companion.
func fullHealthPolicyPath(explicit, config string) string {
	if explicit != "" || config == "" {
		return explicit
	}
	abs, err := filepath.Abs(config)
	if err != nil {
		return ""
	}
	companion := abs + ".full-health.json"
	if _, err := os.Lstat(companion); err == nil {
		return companion
	}
	return ""
}

func main() {
	syscall.Umask(0077)
	if len(os.Args) == 2 && os.Args[1] == "check" {
		if e := check(); e != nil {
			log.Fatal(e)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "install" {
		if e := install(); e != nil {
			log.Fatal(e)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Println(version)
		return
	}
	verify := flag.Bool("validate", false, "check config without starting the service")
	file := flag.String("config", "", "local config JSON")
	full := flag.String("full-health-policy", "", "optional local diagnostic targets policy")
	strictCoverage := flag.Bool("validate-full-coverage", false, "check required latency and route coverage without probing")
	fullCheck := flag.Bool("validate-full-health", false, "verify a local full-check policy without probing targets")
	db := flag.String("db", "vpslens.db", "SQLite path")
	port := flag.Int("port", 18765, "loopback port")
	flag.Parse()
	if flag.NArg() != 0 {
		log.Fatal("unexpected argument")
	}
	var c Config
	if err := decode(bytes.NewReader(initial), &c); err != nil {
		log.Fatal(err)
	}
	if *file != "" {
		f, e := os.Open(*file)
		if e != nil {
			log.Fatal(e)
		}
		c = Config{}
		if e = decode(f, &c); e != nil {
			log.Fatal(e)
		}
		f.Close()
	}
	c.fullHealthPolicy = fullHealthPolicyPath(*full, *file)
	if *fullCheck || *strictCoverage {
		if c.fullHealthPolicy == "" {
			log.Fatal("a local full-check policy is required")
		}
		dry, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		if e := v65ValidateLocalConfig(dry, c.fullHealthPolicy, *strictCoverage); e != nil {
			log.Fatal(e)
		}
		fmt.Println("VPSLens full health policy and tool preflight OK (no probes sent)")
		return
	}
	if *verify {
		if err := c.validate(); err != nil {
			log.Fatal(err)
		}
		fmt.Println("VPSLens configuration OK")
		return
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if e := run(ctx, c, *db, *port); e != nil {
		log.Fatal(e)
	}
}
