package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"io"
	"net"
	"os"
	"testing"
	"time"
)

// fakeCap: a screen that changes one square each Wait.
type fakeCap struct {
	w, h, n int
	pix     []byte
}

func (f *fakeCap) Name() string     { return "test" }
func (f *fakeCap) Size() (int, int) { return f.w, f.h }
func (f *fakeCap) Wait(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(5 * time.Millisecond):
	}
	f.n++
	return nil
}
func (f *fakeCap) Copy(dst []byte) []image.Rectangle {
	r := image.Rect((f.n*10)%(f.w-20), 5, (f.n*10)%(f.w-20)+20, 25)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			o := (y*f.w + x) * 4
			dst[o], dst[o+1], dst[o+2] = byte(f.n), 200, 50
		}
	}
	return []image.Rectangle{r}
}
func (f *fakeCap) Close() {}

func vncTestDial(t *testing.T, fb *vncFB, trust bool, pw string) (net.Conn, chan error) {
	a, b := net.Pipe()
	done := make(chan error, 1)
	go func() { done <- newVNCClient(a, fb, nil, "smooth", "test", trust).serve(pw) }()
	return b, done
}

func readN(t *testing.T, r io.Reader, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestVNCHandshakeAndUpdates(t *testing.T) {
	for _, enc := range []int32{7, 16, 0} {
		fb := newVNCFB(func() (vncCapturer, error) { return &fakeCap{w: 200, h: 100}, nil })
		c, done := vncTestDial(t, fb, true, "")
		c.SetDeadline(time.Now().Add(5 * time.Second))
		if v := readN(t, c, 12); string(v) != "RFB 003.008\n" {
			t.Fatalf("version %q", v)
		}
		c.Write([]byte("RFB 003.008\n"))
		if st := readN(t, c, 2); st[0] != 1 || st[1] != 1 {
			t.Fatalf("security %v", st)
		}
		c.Write([]byte{1})
		if res := readN(t, c, 4); binary.BigEndian.Uint32(res) != 0 {
			t.Fatal("security result")
		}
		c.Write([]byte{1})
		si := readN(t, c, 24)
		if binary.BigEndian.Uint16(si) != 200 || binary.BigEndian.Uint16(si[2:]) != 100 {
			t.Fatalf("size %v", si[:4])
		}
		readN(t, c, int(binary.BigEndian.Uint32(si[20:])))
		// encodings: enc, JPEG quality 8, Cursor, DesktopSize
		m := []byte{2, 0, 0, 4}
		for _, e := range []int32{enc, -24, -239, -223} {
			m = binary.BigEndian.AppendUint32(m, uint32(e))
		}
		c.Write(m)
		c.Write([]byte{3, 0, 0, 0, 0, 0, 0, 200, 0, 100}) // full
		hd := readN(t, c, 4)
		if hd[0] != 0 {
			t.Fatalf("update type %d", hd[0])
		}
		n := binary.BigEndian.Uint16(hd[2:])
		if n < 2 {
			t.Fatalf("enc %d: %d rects", enc, n)
		}
		c.Write([]byte{3, 1, 0, 0, 0, 0, 0, 200, 0, 100}) // incremental: the moving square
		c.Close()
		<-done
		if fb.viewers() != 0 {
			t.Fatal("viewer still attached")
		}
	}
}

func TestVNCPassword(t *testing.T) {
	fb := newVNCFB(func() (vncCapturer, error) { return &fakeCap{w: 64, h: 64}, nil })
	c, done := vncTestDial(t, fb, false, "secret12")
	c.SetDeadline(time.Now().Add(5 * time.Second))
	readN(t, c, 12)
	c.Write([]byte("RFB 003.008\n"))
	if st := readN(t, c, 2); st[1] != 2 {
		t.Fatalf("security %v", st)
	}
	c.Write([]byte{2})
	ch := readN(t, c, 16)
	c.Write(vncAuthResponse("secret12", ch))
	if res := readN(t, c, 4); binary.BigEndian.Uint32(res) != 0 {
		t.Fatal("right password refused")
	}
	c.Close()
	<-done
	c, done = vncTestDial(t, fb, false, "secret12")
	c.SetDeadline(time.Now().Add(5 * time.Second))
	readN(t, c, 12)
	c.Write([]byte("RFB 003.008\n"))
	readN(t, c, 2)
	c.Write([]byte{2})
	ch = readN(t, c, 16)
	c.Write(vncAuthResponse("wrong", ch))
	if res := readN(t, c, 4); binary.BigEndian.Uint32(res) != 1 {
		t.Fatal("wrong password let in")
	}
	c.Close()
	<-done
}

func TestVNCDirtyTake(t *testing.T) {
	var d vncDirty
	d.reset(1920, 1080)
	d.mark(image.Rect(0, 0, 1920, 1080))
	rs := d.take(1920, 1080)
	area := 0
	for _, r := range rs {
		area += r.Dx() * r.Dy()
		if r.Dx() > 1024 || r.Dx()*r.Dy() > 65536 {
			t.Fatalf("rect too big %v", r)
		}
	}
	if area != 1920*1080 {
		t.Fatalf("covered %d", area)
	}
	if d.take(1920, 1080) != nil {
		t.Fatal("not cleared")
	}
	d.mark(image.Rect(100, 100, 101, 101))
	if rs := d.take(1920, 1080); len(rs) != 1 || rs[0] != image.Rect(64, 64, 128, 128) {
		t.Fatalf("one pixel: %v", rs)
	}
}

func TestVNCCompact(t *testing.T) {
	for n, want := range map[int][]byte{10: {10}, 200: {0xc8, 1}, 20000: {0xa0, 0x9c, 1}} {
		var b bytes.Buffer
		vncCompact(&b, n)
		if !bytes.Equal(b.Bytes(), want) {
			t.Fatalf("%d: %x", n, b.Bytes())
		}
	}
}

// TestVNCLive serves the real screen on 127.0.0.1:5999 for a VNC viewer (AT_VNC_LIVE=1).
func TestVNCLive(t *testing.T) {
	if os.Getenv("AT_VNC_LIVE") == "" {
		t.Skip("set AT_VNC_LIVE=1")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:5999")
	if err != nil {
		t.Fatal(err)
	}
	fb := newVNCFB(vncOpenCapture)
	mode := os.Getenv("AT_VNC_MODE")
	deadline := time.Now().Add(10 * time.Minute)
	for time.Now().Before(deadline) {
		ln.(*net.TCPListener).SetDeadline(deadline)
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			err := newVNCClient(c, fb, nil, mode, "Action Tunnel · test", true).serve("")
			t.Logf("viewer left: %v", err)
		}()
	}
}
