package main

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/base64"
	"fmt"
	"io"
	"net/netip"
	"sort"
	"strings"
)

//go:embed cn.txt
var mainlandData string
var cnRanges = func() []byte {
	z, e := gzip.NewReader(base64.NewDecoder(base64.StdEncoding, strings.NewReader(mainlandData)))
	if e != nil {
		panic(e)
	}
	defer z.Close()
	b, e := io.ReadAll(z)
	if e != nil || len(b)%32 != 0 {
		panic("invalid geolocation data")
	}
	return b
}()

func inMainland(ip netip.Addr) bool {
	if !ip.IsValid() {
		return false
	}
	var addr [16]byte
	copy(addr[16-len(ip.AsSlice()):], ip.AsSlice())
	i := sort.Search(len(cnRanges)/32, func(i int) bool { return bytes.Compare(cnRanges[i*32+16:i*32+32], addr[:]) >= 0 })
	return i*32 < len(cnRanges) && bytes.Compare(cnRanges[i*32:i*32+16], addr[:]) <= 0
}

type QualityLabel struct {
	Transit, Raw, Line string
	EntryTTL           int
	EntryAS            uint32
	Approximate        bool
}

// A network label is a heuristic, separate from reachability and verified evidence.
func qualityLabel(hops []Hop) *QualityLabel {
	q := &QualityLabel{Transit: "NoData", Raw: "NoData"}
	as := make([]uint32, len(hops))
	seen := map[uint32]bool{}
	entry := -1
	for i, h := range hops {
		ip, e := netip.ParseAddr(h.Address)
		if e != nil {
			p, err := netip.ParsePrefix(h.Address)
			if err != nil {
				continue
			}
			ip = p.Addr()
			q.Approximate = true
		}
		if !publicIP(ip) {
			continue
		}
		a := h.AS
		if strings.HasPrefix(ip.String(), "59.43.") {
			a = 4809
		}
		as[i] = a
		seen[a] = true
		if entry < 0 && inMainland(ip) {
			entry = i
		}
	}
	// An overseas PoP can use an address registered in mainland China.
	// Only shift a near-origin 163 estimate across a sustained latency step
	// with two consecutive CN2 observations. A single slow reply is insufficient.
	for k := entry; k >= 0 && k+2 < len(hops) && as[k] == 4134; k++ {
		a, b, c := hops[k], hops[k+1], hops[k+2]
		if a.MS == nil || *a.MS <= 0 || *a.MS > 5 || b.TTL != a.TTL+1 {
			break
		}
		if as[k+1] == 4134 {
			continue
		}
		if as[k+1] == 4809 && as[k+2] == 4809 && b.MS != nil && c.MS != nil &&
			c.TTL == b.TTL+1 && *b.MS-*a.MS >= 60 && *c.MS-*a.MS >= 60 {
			entry = k + 1
			q.Transit = "AS4134"
		}
		break
	}
	if entry >= 0 && as[entry] == 17676 {
		entry++
	}
	if entry >= 0 && entry < len(as) {
		q.EntryTTL = hops[entry].TTL
		q.EntryAS = as[entry]
		for j := entry - 1; j >= 0 && q.Transit == "NoData"; j-- {
			a := as[j]
			if a == 0 || routeNetwork(a) != "" || a == 4808 || a == 4538 || a == 7497 {
				continue
			}
			q.Transit = carriers[a]
			if q.Transit == "" {
				q.Transit = fmt.Sprintf("AS%d", a)
			}
			break
		}
		switch q.EntryAS {
		case 4809:
			q.Raw = "CN2GIA"
			if q.EntryTTL > 1 {
				if seen[23764] {
					q.Raw = "CTGGIA"
				}
			} else {
				for j := entry; j < len(as); j++ {
					if as[j] == 4809 || as[j] == 23764 {
						continue
					}
					if strings.HasPrefix(hops[j].Address, "202.97.") {
						q.Raw = "CN2GT"
					}
					break
				}
			}
		case 23764:
			q.Raw = "CTGGIA"
		case 4837:
			q.Raw = "4837"
			if entry > 0 && as[entry-1] == 10099 && hops[entry-1].TTL+1 == q.EntryTTL {
				q.Raw = "10099"
			}
		case 10099:
			q.Raw = "10099"
			if seen[9929] {
				q.Raw = "9929"
			}
		case 9808:
			q.Raw = "CMI"
			if seen[58807] {
				q.Raw = "CMIN2"
			}
		case 4134:
			q.Raw = "163"
		case 58807:
			q.Raw = "CMIN2"
		case 58453:
			q.Raw = "CMI"
		case 9929:
			q.Raw = "9929"
		case 4538:
			q.Raw = "CERNET"
		case 7497:
			q.Raw = "CSTNET"
		}
	}
	if q.Raw == "NoData" {
		for _, x := range []struct {
			n uint32
			s string
		}{{58807, "CMIN2"}, {9929, "9929"}, {10099, "10099"}, {4809, "CN2"}, {9808, "CMI"}, {4134, "163"}, {4837, "4837"}} {
			if seen[x.n] {
				q.Raw = x.s
				break
			}
		}
	}
	q.Line = q.Raw
	return q
}

// Never mix independent jobs or reuse old observations to promote a label.
func applyQualityBatch(paths []HealthPath) {
	gia := false
	for _, p := range paths {
		if p.Source == "live" && p.Trace != nil && p.Trace.Quality != nil && strings.HasSuffix(p.Trace.Quality.Raw, "GIA") {
			gia = true
		}
	}
	if gia {
		for _, p := range paths {
			if p.Source == "live" && p.Trace != nil && p.Trace.Quality != nil && p.Trace.Quality.Raw == "CN2GT" {
				p.Trace.Quality.Line = "CN2GIA"
			}
		}
	}
}
