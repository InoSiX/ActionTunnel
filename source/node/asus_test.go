package main

import "testing"

func TestAsusParse(t *testing.T) {
	for _, in := range []string{
		`{"netdev":{"INTERNET_rx":0x1a2b,"INTERNET_tx":0x10 },}`,
		`"productid":"RT-AX88U","firmver":"3.0.0.4",`,
	} {
		if _, err := asusParse([]byte(in)); err != nil {
			t.Errorf("%s: %v", in, err)
		}
	}
	if _, err := asusParse([]byte(`{"a":"b":"c"}`)); err == nil {
		t.Error("broken answer accepted")
	}
}
