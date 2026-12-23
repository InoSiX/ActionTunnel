package main

import (
	"io"
	"net"
	"testing"
)

func TestVNCDiffAndKeys(t *testing.T) {
	w, h := 200, 100
	prev, cur := make([]byte, w*h*4), make([]byte, w*h*4)
	if r := vncDiff(prev, cur, w, h); len(r) != 0 {
		t.Fatal(r)
	}
	cur[(70*w+199)*4] = 1
	r := vncDiff(prev, cur, w, h)
	if len(r) != 1 || r[0].Min.X != 192 || r[0].Max.X != 200 || r[0].Min.Y != 64 || r[0].Max.Y != 100 {
		t.Fatal(r)
	}
	if len(vncDiff(prev, cur, w, h)) != 0 {
		t.Fatal("prev not brought up to date")
	}
	if k, ok := vncVirtualKey(0xffc9); !ok || k.vk != 0x7b {
		t.Fatal("F12", k)
	}
	if vncKeysymRune('a') != 'a' || vncKeysymRune(0x010020ac) != '€' || vncKeysymRune(0xffe1) != 0 {
		t.Fatal("runes")
	}
}

// the service's side and the helper's side of the Windows helper, with an echo as the server
func TestVNCHelper(t *testing.T) {
	viewer, far := net.Pipe()
	shown := make(chan int, 1)
	done := make(chan error, 1)
	go func() {
		done <- vncViaHelper(far, vncHelperJob{Mode: "eco", Password: "pw", Trust: true}, func(m int) { shown <- m }, func(arg string) (func(), error) {
			go vncHelperRun(arg, func(c net.Conn, job vncHelperJob, onShown func(int)) error {
				if job.Mode != "eco" || job.Password != "pw" || !job.Trust {
					t.Error("job", job)
				}
				onShown(8)
				b := make([]byte, 5)
				io.ReadFull(c, b)
				c.Write(b)
				io.Copy(io.Discard, c)
				return nil
			})
			return func() {}, nil
		})
	}()
	if m := <-shown; m != 8 {
		t.Fatal(m)
	}
	viewer.Write([]byte("hello"))
	b := make([]byte, 5)
	if _, err := io.ReadFull(viewer, b); err != nil || string(b) != "hello" {
		t.Fatal(string(b), err)
	}
	viewer.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
