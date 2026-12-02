//go:build linux

package main

import (
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestPTYSizeAndOutput(t *testing.T) {
	cmd := exec.Command("sh", "-c", "stty size; tty -s && echo isatty; read x; echo got:$x")
	p, err := startPTY(cmd, 100, 30)
	if err != nil {
		t.Skip("no pty here:", err)
	}
	defer p.Close()
	out := make(chan string, 1)
	go func() { b, _ := io.ReadAll(p); out <- string(b) }()
	time.Sleep(300 * time.Millisecond)
	p.Write([]byte("abc\r"))
	cmd.Process.Wait()
	var s string
	select {
	case s = <-out:
	case <-time.After(3 * time.Second):
		p.Close()
		s = <-out
	}
	for _, want := range []string{"30 100", "isatty", "got:abc"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in %q", want, s)
		}
	}
}
