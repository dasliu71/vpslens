package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"
)

func TestDistributionDefaults(t *testing.T) {
	raw, err := os.ReadFile("config.example.json")
	if err != nil || !bytes.Equal(raw, initial) {
		t.Fatalf("example and defaults diverged: %v", err)
	}
	var c Config
	if decode(bytes.NewReader(initial), &c) != nil || c.validate() != nil || c.Name != "Local" ||
		c.Token != "" || c.Endpoint != "" || c.Interface != "" || c.PanelOrigin != "" ||
		len(c.Agents)+len(c.Plans)+len(c.Targets)+len(c.ICMP)+len(c.Returns)+len(c.SpeedOrigins) != 0 {
		t.Fatal("release must have no personal values or probe targets")
	}
}
func TestProbeGroupsHideFingerprints(t *testing.T) {
	info := HostInfo{Targets: map[string]string{"tcp/site": sum("tcp/site")}}
	out := publicNodes([]Node{{Info: info}, {Info: info}})
	b, _ := json.Marshal(out)
	if bytes.Contains(b, []byte(sum("tcp/site"))) || info.Targets["tcp/site"] != sum("tcp/site") ||
		out[0].Info.Targets["tcp/site"] != out[1].Info.Targets["tcp/site"] {
		t.Fatal("fingerprint disclosure or lost grouping")
	}
}
func TestMaskBeforeUpload(t *testing.T) {
	r := Trace{Hops: []Hop{{Address: "10.0.0.1"}, {Address: "1.71.103.111"}, {Address: "2001:4860:4860::8888"}}}
	r.prepareUpload()
	if r.Hops[0].Address != "" || r.Hops[1].Address != "1.71.103.0" || r.Hops[1].AS != 4809 ||
		r.Hops[2].Address != "2001:4860:4860::" {
		t.Fatal("agent masking")
	}
	r.identifyReported()
	if r.Hops[1].AS != 4809 {
		t.Fatal("lost network attribution")
	}
}
func TestBrowserOrigin(t *testing.T) {
	s := newServer(testDB(t), Config{Name: "Local"})
	req := httptest.NewRequest("POST", "http://localhost/api/login", nil)
	req.Header.Set("Origin", "https://other.invalid")
	req.Header.Set("X-VPSLens", "1")
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}
