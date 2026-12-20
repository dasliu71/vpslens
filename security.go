package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Options struct {
	PanelOrigin  string
	ICMP         map[string]string
	Returns      map[string]string
	SpeedOrigins map[string]string
	SpeedPort    int
	HourlyMiB    int
	AlertPercent int
}
type control struct {
	admin       string
	guard       sync.Mutex
	loginWindow int64
	misses      int
	pending     map[string]bool

	ctx   *routeWorker
	meter meter
}

func validOrigin(v string) bool {
	u, e := url.Parse(v)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && "https://"+u.Host == v && regexp.MustCompile(`^https://[a-zA-Z0-9.\[\]:-]+$`).MatchString(v)
}
func (c Config) optionsCheck() error {
	if c.PanelOrigin != "" && !validOrigin(c.PanelOrigin) {
		return errors.New("PanelOrigin must be an HTTPS origin without trailing slash")
	}
	if c.SpeedPort != 0 && (c.SpeedPort < 1024 || c.SpeedPort > 65535 || c.Endpoint == "" || c.PanelOrigin == "") {
		return errors.New("agent SpeedPort requires PanelOrigin and Endpoint")
	}
	if c.HourlyMiB < 0 || c.HourlyMiB > 4096 || c.AlertPercent < 0 || c.AlertPercent > 100 {
		return errors.New("invalid limits")
	}
	for id, v := range c.SpeedOrigins {
		if !validOrigin(v) || c.PanelOrigin == "" || id != c.Name && c.Agents[id] == "" {
			return errors.New("invalid speed origin or node")
		}
	}
	if len(c.ICMP)+len(c.Targets) > 12 || len(c.Returns) > 6 {
		return errors.New("at most 12 metrics targets and 6 return paths")
	}
	for _, m := range []map[string]string{c.ICMP, c.Returns} {
		for k, v := range m {
			ip, err := netip.ParseAddr(v)
			if !label.MatchString(k) || err != nil || ip.Zone() != "" || !publicIP(ip) {
				return errors.New("ICMP/Returns require named public IP literals")
			}
		}
	}
	return nil
}
func publicIP(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return false
	}
	for _, s := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "2001:db8::/32", "64:ff9b::/96"} {
		if netip.MustParsePrefix(s).Contains(a) {
			return false
		}
	}
	return true
}
func randomID() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
func sum(v string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(v))) }
func keyFile(path string) (string, error) {
	raw, e := os.ReadFile(path)
	if os.IsNotExist(e) {
		v := randomID()
		f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return "", e
		}
		_, e = f.WriteString(v + "\n")
		ce := f.Close()
		if e != nil {
			return "", e
		}
		return v, ce
	}
	if e != nil {
		return "", e
	}
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 {
		return "", errors.New("access key must be a private regular file")
	}
	v := strings.TrimSpace(string(raw))
	if len(v) < 32 {
		return "", errors.New("invalid local access key")
	}
	return v, nil
}
func schema(db *sql.DB) error {
	_, e := db.Exec(`
 CREATE TABLE IF NOT EXISTS calibration(node TEXT PRIMARY KEY,start INTEGER,mode TEXT,body BLOB);
 CREATE TABLE IF NOT EXISTS sessions(id TEXT PRIMARY KEY,expires INTEGER NOT NULL);
 CREATE TABLE IF NOT EXISTS traces(node TEXT, label TEXT, stamp INTEGER, signature TEXT, payload TEXT, PRIMARY KEY(node,label,stamp));
 CREATE TABLE IF NOT EXISTS events(node TEXT, label TEXT, start INTEGER, stop INTEGER DEFAULT 0,PRIMARY KEY(node,label,start));
 CREATE INDEX IF NOT EXISTS open_events ON events(node,stop);
 CREATE TABLE IF NOT EXISTS speeds(id INTEGER PRIMARY KEY,node TEXT,stamp INTEGER,body TEXT);
 CREATE INDEX IF NOT EXISTS speed_node ON speeds(node,stamp);
 `)
	return e
}
func (s *server) authorized(r *http.Request) bool {
	c, e := r.Cookie("vs_device")
	if e != nil || len(c.Value) != 43 || s.admin == "" {
		return false
	}
	var ok int
	return s.db.QueryRow("SELECT 1 FROM sessions WHERE id=? AND expires>?", sum(s.admin+c.Value), time.Now().Unix()).Scan(&ok) == nil
}
func (s *server) account(w http.ResponseWriter, r *http.Request) {
	now := time.Now().Unix()
	cookie := http.Cookie{Name: "vs_device", HttpOnly: true, SameSite: http.SameSiteStrictMode, Path: "/", Secure: s.cfg.PanelOrigin != "" || r.TLS != nil, MaxAge: -1}
	if r.URL.Path == "/api/logout" {
		if c, e := r.Cookie(cookie.Name); e == nil {
			if _, e = s.db.Exec("DELETE FROM sessions WHERE id=?", sum(s.admin+c.Value)); e != nil {
				w.WriteHeader(500)
				return
			}
		}
	} else {
		s.guard.Lock()
		defer s.guard.Unlock()
		if now-s.loginWindow >= 60 {
			s.loginWindow = now
			s.misses = 0
		}
		if s.misses >= 8 {
			w.WriteHeader(429)
			return
		}
		var in struct {
			Key      string
			Remember bool
		}
		if decode(http.MaxBytesReader(w, r.Body, 1024), &in) != nil || s.admin == "" || subtle.ConstantTimeCompare([]byte(sum(in.Key)), []byte(sum(s.admin))) != 1 {
			s.misses++
			w.WriteHeader(401)
			return
		}
		s.misses = 0
		ttl := int64(12 * 3600)
		cookie.MaxAge = 0
		if in.Remember {
			ttl = 30 * day
			cookie.MaxAge = int(ttl)
		}
		cookie.Value = randomID()
		s.db.Exec("DELETE FROM sessions WHERE expires<=?", now)
		if _, e := s.db.Exec("INSERT INTO sessions VALUES(?,?)", sum(s.admin+cookie.Value), now+ttl); e != nil {
			w.WriteHeader(500)
			return
		}
	}
	http.SetCookie(w, &cookie)
	w.WriteHeader(204)
}
func (s *server) gate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, e := net.SplitHostPort(host); e == nil {
			host = h
		}
		if host != "127.0.0.1" && host != "localhost" && host != "::1" && "https://"+r.Host != s.cfg.PanelOrigin {
			w.WriteHeader(403)
			return
		}
		connect := "'self'"
		for _, origin := range s.cfg.SpeedOrigins {
			connect += " " + origin
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src "+connect+"; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Permissions-Policy", "geolocation=(), camera=(), microphone=()")
		w.Header().Set("Cache-Control", "private, no-store, no-transform")
		path := r.URL.Path
		if path == "/measure" || path == "/api/measure" {
			if !s.ctx.diagnostic.TryRLock() {
				w.WriteHeader(409)
				return
			}
			defer s.ctx.diagnostic.RUnlock()
			s.meter.serve(w, r, s.admin, s.cfg)
			return
		}
		if path != "/api/report" && path != "/api/health-agent" {
			if origin := r.Header.Get("Origin"); origin != "" && r.Method != "GET" && r.Method != "HEAD" {
				allowed := s.cfg.PanelOrigin
				if allowed == "" {
					allowed = "http://" + r.Host
				}
				if origin != allowed {
					w.WriteHeader(http.StatusForbidden)
					return
				}
			}
			if r.Method != "GET" && r.Method != "HEAD" {
				if r.Header.Get("X-VPSLens") != "1" || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
					w.WriteHeader(403)
					return
				}
			}
			if strings.HasPrefix(path, "/api/") && path != "/api/login" && !s.authorized(r) {
				w.WriteHeader(401)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
