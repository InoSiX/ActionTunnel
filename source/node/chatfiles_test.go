package main

import "testing"

func TestDCCSendParse(t *testing.T) {
	for in, want := range map[string]string{
		`DCC SEND "my file.txt" 3232235777 5000 1234`: "my file.txt|5000|1234|",
		`DCC SEND a.zip 3232235777 0 99 77`:           "a.zip|0|99|77",
	} {
		x := dccSendRe.FindStringSubmatch(in)
		if x == nil {
			t.Fatalf("%q not parsed", in)
		}
		n := x[1]
		if n == "" {
			n = x[2]
		}
		if got := n + "|" + x[4] + "|" + x[5] + "|" + x[6]; got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if cleanChatName(`..\..\evil.exe`) != "evil.exe" {
		t.Error(cleanChatName(`..\..\evil.exe`))
	}
}
