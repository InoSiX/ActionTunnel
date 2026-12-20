package main

import (
	"encoding/json"
	"testing"
)

func TestAsusParse(t *testing.T) {
	for _, in := range []string{
		`{"netdev":{"INTERNET_rx":0x1a2b,"INTERNET_tx":0x10 },}`,
		`"productid":"RT-AX88U","firmver":"3.0.0.4",`,
	} {
		if _, err := asusParse([]byte(in)); err != nil {
			t.Errorf("%s: %v", in, err)
		}
	}
	if _, err := asusParse([]byte(`{"a":"b" "c"}`)); err == nil {
		t.Error("broken answer accepted")
	}
}

// GT-AX6000: the object brace after the hook name is missing (seen on SiX-NAS, 2026-12-20)
func TestAsusParseMissingBrace(t *testing.T) {
	for _, in := range []string{
		`{ "memory_usage":"mem_total":"1048576","mem_free":"300000","mem_used":"748576"}`,
		`{ "cpu_usage":"cpu1_total":"82592879","cpu1_usage":"1234"}`,
	} {
		m, err := asusParse([]byte(in))
		if err != nil || len(m) != 1 {
			t.Fatalf("%s: %v %v", in, m, err)
		}
		for _, v := range m {
			var o map[string]string
			if json.Unmarshal(v, &o) != nil || len(o) < 2 {
				t.Fatalf("%s: inner %s", in, v)
			}
		}
	}
}
