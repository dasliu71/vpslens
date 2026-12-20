package main

import (
	"bytes"
	"testing"
)

func TestHealthChunkAssemblyOrderAliasRetryAndReplay(t *testing.T) {
	id := "assigned-health-run-01"
	data := bytes.Repeat([]byte{42}, healthChunkBytes*2+3)
	chunks, e := healthSplit(id, data)
	if e != nil || len(chunks) != 3 {
		t.Fatal(len(chunks), e)
	}
	a := healthAssembly{run: id}
	for _, i := range []int{2, 0, 2} {
		out, e := a.push(chunks[i])
		if out != nil || e != nil {
			t.Fatal(i, e)
		}
	}
	bad := chunks[0]
	bad.Data = bytes.Clone(bad.Data)
	bad.Data[0] = 44
	if _, e = a.push(bad); e == nil {
		t.Fatal("changed replay was accepted")
	}
	bad = chunks[1]
	bad.Run = "assigned-health-run-02"
	if _, e = a.push(bad); e == nil {
		t.Fatal("foreign run accepted")
	}
	out, e := a.push(chunks[1])
	if !bytes.Equal(out, data) || e != nil {
		t.Fatal(e)
	}
	out, e = a.push(chunks[1])
	if out != nil || e != nil {
		t.Fatal("replayed complete result", e)
	}
	if _, e = healthSplit(id, make([]byte, healthMaxReport+1)); e == nil {
		t.Fatal("oversized report")
	}
}
