package main

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"testing"
	"time"
)

// A stand-in for usbip.exe: it connects, asks for the device and, like the real one, does not
// return until the answer is in.
func TestUsbAttachViaAnswersWhileRunning(t *testing.T) {
	here, there, err := tcpLoopPair()
	if err != nil {
		t.Fatal(err)
	}
	defer there.Close()
	go usbipServeHandshake(there, []usbDevInfo{{BusID: "1-2", Vendor: 0x1234}})
	var client net.Conn
	conn, out, err := usbAttachVia(here, usbModeLossless, 5*time.Second, func(ctx context.Context, host string, port int) ([]byte, error) {
		var err error
		client, err = net.Dial("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			return nil, err
		}
		d, _ := ctx.Deadline()
		client.SetDeadline(d)
		info, err := usbipImport(client, "1-2")
		if err != nil {
			return nil, err
		}
		return []byte(fmt.Sprintf("successfully attached to port 1 (%04x)", info.Vendor)), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	defer client.Close()
	if out != "successfully attached to port 1 (1234)" {
		t.Fatal(out)
	}
}

// A program that fails without connecting is tried on other addresses and its error returned.
func TestUsbAttachViaFailure(t *testing.T) {
	here, there, err := tcpLoopPair()
	if err != nil {
		t.Fatal(err)
	}
	defer here.Close()
	defer there.Close()
	n := 0
	_, _, err = usbAttachVia(here, usbModeLossless, time.Second, func(context.Context, string, int) ([]byte, error) {
		n++
		return []byte("driver not found"), fmt.Errorf("exit status 1")
	})
	if err == nil || n == 0 {
		t.Fatal(err, n)
	}
}

func TestUsbipWin2Args(t *testing.T) {
	if a := usbipWin2Args("127.0.0.1", 50000, "1-2"); a[0] != "--tcp-port" || a[2] != "attach" {
		t.Fatal(a)
	}
}
