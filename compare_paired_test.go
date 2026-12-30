package main

import (
	"testing"
	"time"
)

func TestPairedComparisonCountsOriginalWindow(t *testing.T) {
	db := testDB(t)
	end := time.Date(2026, 12, 20, 16, 0, 0, 0, time.UTC).Unix()
	key := "tcp/fixture"
	tx, e := db.Begin()
	if e != nil {
		t.Fatal(e)
	}
	for i := 1; i <= 1440; i++ {
		stamp := end - int64(1440-i)*60
		for _, node := range []string{"A", "B"} {
			if node == "A" && i <= 100 || node == "B" && i > 1340 {
				continue
			}
			valid := 1
			v := float64(10)
			if node == "B" {
				v = 20
			}
			if node == "A" && i > 100 && i <= 130 || node == "B" && i > 1310 && i <= 1340 {
				valid = 0
				v = 0
			}
			if _, e = tx.Exec("INSERT INTO samples VALUES(?,?,?,?,?,?,?)", node, key, 60, stamp, v, valid, 1); e != nil {
				t.Fatal(e)
			}
		}
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	list := []Comparison{}
	for _, name := range []string{"A", "B"} {
		r, e := compare(db, name, key, end, 1, false)
		if e != nil {
			t.Fatal(e)
		}
		list = append(list, r)
	}
	nodes := []Node{{Name: "A", Info: HostInfo{Targets: map[string]string{key: "same"}}}, {Name: "B", Info: HostInfo{Targets: map[string]string{key: "same"}}}}
	if e = pairComparisons(db, list, nodes, key, end, 1, false); e != nil {
		t.Fatal(e)
	}
	if list[0].Planned != 1440 || list[0].N != 1340 || list[0].Failed != 30 || list[0].Paired != 1180 || list[1].Paired != 1180 || *list[0].PairedP95 != 10 || *list[1].PairedP95 != 20 {
		t.Fatalf("incorrect pair evidence: %+v", list)
	}
	nodes[1].Info.Targets[key] = "different"
	list[0].Paired = 0
	list[1].Paired = 0
	if e = pairComparisons(db, list, nodes, key, end, 1, false); e != nil || list[0].Paired != 0 {
		t.Fatal("mismatched target compared")
	}
}
