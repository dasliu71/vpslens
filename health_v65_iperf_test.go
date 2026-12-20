package main

import (
	"strings"
	"testing"
)

func TestV65IPerfValidatesPeerDirectionAndEffectiveSample(t *testing.T) {
	target, lim := v65SampleFixture()
	fixture := `{"start":{"connected":[{"remote_host":"1.1.1.1","remote_port":5201}],"test_start":{"protocol":"TCP","num_streams":1,"omit":0,"reverse":1}},"end":{"sum_sent":{"retransmits":3},"sum_received":{"bytes":400000,"seconds":2}}}`
	out, err := v65DecodeIPerf([]byte(fixture), target, v65Download, lim)
	if err != nil || out.Mbps() != 1.6 || out.Retransmissions == nil || *out.Retransmissions != 3 {
		t.Fatalf("valid fixture rejected: %+v %v", out, err)
	}
	for _, pair := range [][2]string{
		{`"reverse":1`, `"reverse":0`}, {`"reverse":1`, `"duration":2`}, {`1.1.1.1`, `1.0.0.1`}, {`5201`, `5202`}, {`TCP`, `UDP`}, {`400000`, `500001`}, {`"seconds":2`, `"seconds":0.02`},
	} {
		if _, err = v65DecodeIPerf([]byte(strings.Replace(fixture, pair[0], pair[1], 1)), target, v65Download, lim); err == nil {
			t.Errorf("accepted invalid evidence: %q", pair)
		}
	}
}
