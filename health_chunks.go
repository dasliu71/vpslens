package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
)

const (
	healthChunkBytes  = 8192
	healthMaxChunks   = 32
	healthMaxReport   = healthChunkBytes * healthMaxChunks
	healthWireVersion = 1
)

type HealthChunk struct {
	Version      int
	Run          string
	Index, Count int
	Digest       string
	Data         []byte
}

// The authenticated endpoint must scope assembly by node and the server-issued
// run, and discard buffers at expiry. No unrequested bytes are accepted.
type healthAssembly struct {
	run      string
	count    int
	digest   string
	parts    map[int][]byte
	total    int
	complete bool
}

func healthSplit(run string, body []byte) ([]HealthChunk, error) {
	if !healthToken.MatchString(run) || len(body) == 0 || len(body) > healthMaxReport {
		return nil, errors.New("invalid health payload")
	}
	sum := sha256.Sum256(body)
	count := (len(body) + healthChunkBytes - 1) / healthChunkBytes
	out := make([]HealthChunk, 0, count)
	for i := 0; i < count; i++ {
		part := body[i*healthChunkBytes : min((i+1)*healthChunkBytes, len(body))]
		out = append(out, HealthChunk{Version: healthWireVersion, Run: run, Index: i, Count: count, Digest: hex.EncodeToString(sum[:]), Data: bytes.Clone(part)})
	}
	return out, nil
}
func (a *healthAssembly) push(c HealthChunk) ([]byte, error) {
	if a.run == "" || c.Run != a.run || c.Version != healthWireVersion || c.Index < 0 || c.Count < 1 || c.Count > healthMaxChunks || c.Index >= c.Count ||
		len(c.Data) == 0 || len(c.Data) > healthChunkBytes || (c.Index < c.Count-1 && len(c.Data) != healthChunkBytes) || len(c.Digest) != 64 {
		return nil, errors.New("invalid health chunk")
	}
	if _, e := hex.DecodeString(c.Digest); e != nil {
		return nil, errors.New("invalid health digest")
	}
	if a.parts == nil {
		a.parts = make(map[int][]byte, c.Count)
		a.count, a.digest = c.Count, c.Digest
	}
	if a.count != c.Count || a.digest != c.Digest {
		return nil, errors.New("inconsistent report identity")
	}
	if prev, ok := a.parts[c.Index]; ok {
		if !bytes.Equal(prev, c.Data) {
			return nil, errors.New("nonidentical chunk replay")
		}
		return nil, nil
	}
	n := a.total + len(c.Data)
	if n > healthMaxReport {
		return nil, errors.New("health report limit")
	}
	a.total = n
	a.parts[c.Index] = bytes.Clone(c.Data)
	if len(a.parts) != a.count || a.complete {
		return nil, nil
	}
	out := make([]byte, 0, a.total)
	for i := 0; i < a.count; i++ {
		out = append(out, a.parts[i]...)
	}
	if sum := sha256.Sum256(out); fmt.Sprintf("%x", sum) != a.digest {
		return nil, errors.New("assembled report digest mismatch")
	}
	a.complete = true
	return out, nil
}
