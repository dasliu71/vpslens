package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestHealthExternalMockServices(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ip":
			fmt.Fprintln(w, "59.43.1.7")
		case "/bgp":
			if r.URL.Query().Get("resource") != "59.43.1.7" {
				w.WriteHeader(400)
				return
			}
			fmt.Fprintln(w, `{"data":{"prefix":"59.43.1.0/24","asns":["4809"]}}`)
		case "/bw":
			if r.Method == "GET" {
				w.Write(make([]byte, 4<<20))
				return
			}
			n, e := io.Copy(io.Discard, r.Body)
			if e != nil {
				w.WriteHeader(400)
				return
			}
			fmt.Fprintln(w, n)
		default:
			w.WriteHeader(503)
		}
	}))
	defer server.Close()
	ctx := context.Background()
	a, e := healthEgress(ctx, server.Client(), server.URL+"/ip")
	if e != nil {
		t.Fatal(e)
	}
	got, e := lookupHealthBGP(ctx, server.Client(), server.URL+"/bgp", a)
	if e != nil || got.Origin != 4809 || got.Prefix != "59.43.1.0/24" {
		t.Fatal(got, e)
	}
	bw, e := measureHealthBandwidth(ctx, server.Client(), server.URL+"/bw")
	if e != nil || bw.DownloadBytes != 4<<20 || bw.UploadBytes != 1<<20 {
		t.Fatal(bw, e)
	}
	if _, e := healthEgress(ctx, server.Client(), server.URL+"/fail"); e == nil {
		t.Fatal("accepted 503")
	}
	if (HealthHTTPS{URL: server.URL, Address: netip.MustParseAddr("127.0.0.1")}).validate() == nil {
		t.Fatal("accepted a loopback destination")
	}
}
func TestHealthSTUNTransactionAndMapping(t *testing.T) {
	req := make([]byte, 20)
	binary.BigEndian.PutUint32(req[4:], stunCookie)
	req[8] = 7
	msg := append([]byte(nil), req...)
	binary.BigEndian.PutUint16(msg, 0x101)
	binary.BigEndian.PutUint16(msg[2:], 12)
	msg = append(msg, 0, 0x20, 0, 8, 0, 1, 0, 0, 0, 0, 0, 0)
	binary.BigEndian.PutUint16(msg[26:], 3456^(stunCookie>>16))
	for i, b := range []byte{59, 43, 1, 7} {
		msg[28+i] = b ^ req[4+i]
	}
	got, e := parseHealthSTUN(req, msg)
	if e != nil || got.String() != "59.43.1.7:3456" {
		t.Fatal(got, e)
	}
	msg[8]++
	if _, e = parseHealthSTUN(req, msg); e == nil {
		t.Fatal("accepted replay from incorrect transaction")
	}
}

func TestShortTransferLimits(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/down":
			w.Write(make([]byte, 4<<20))
		case "/up":
			n, err := io.Copy(io.Discard, r.Body)
			if err != nil || n != 1<<20 {
				w.WriteHeader(400)
			}
		default:
			http.Redirect(w, r, "/down", http.StatusFound)
		}
	}))
	defer s.Close()
	c := s.Client()
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	b, err := shortTransfer(context.Background(), c, s.URL+"/down", s.URL+"/up")
	if err != nil || b.DownloadBytes != 4<<20 || b.UploadBytes != 1<<20 {
		t.Fatal(err, b)
	}
	if _, err = shortTransfer(context.Background(), c, s.URL+"/other", s.URL+"/up"); err == nil {
		t.Fatal("redirect accepted")
	}
}
