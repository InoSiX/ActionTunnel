//go:build windows

package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows: GPU use per process from the "GPU Engine" performance counters (the same ones
// Task Manager reads, any GPU brand), network per process from the TCP extended statistics
// of each connection. Both are switched on by /api/top and off a minute after it stops.

const netNote = "TCP traffic per app (UDP is not counted per app)"

var (
	pdh                       = windows.NewLazySystemDLL("pdh.dll")
	pPdhOpenQueryW            = pdh.NewProc("PdhOpenQueryW")
	pPdhAddEnglishCounterW    = pdh.NewProc("PdhAddEnglishCounterW")
	pPdhCollectQueryData      = pdh.NewProc("PdhCollectQueryData")
	pPdhGetFormattedCounterAr = pdh.NewProc("PdhGetFormattedCounterArrayW")
	pPdhCloseQuery            = pdh.NewProc("PdhCloseQuery")

	pSetPerTcpConnEStats  = iphlpapi.NewProc("SetPerTcpConnectionEStats")
	pGetPerTcpConnEStats  = iphlpapi.NewProc("GetPerTcpConnectionEStats")
	pSetPerTcp6ConnEStats = iphlpapi.NewProc("SetPerTcp6ConnectionEStats")
	pGetPerTcp6ConnEStats = iphlpapi.NewProc("GetPerTcp6ConnectionEStats")
)

var gpuTop struct {
	sync.Mutex
	q, c uintptr
}

var gpuInst = regexp.MustCompile(`^pid_(\d+)_.*engtype_(.+)$`)

func gpuByPID() (map[int]float64, error) {
	gpuTop.Lock()
	defer gpuTop.Unlock()
	out := map[int]float64{}
	if gpuTop.q == 0 {
		var q uintptr
		if rc, _, _ := pPdhOpenQueryW.Call(0, 0, uintptr(unsafe.Pointer(&q))); rc != 0 {
			return out, fmt.Errorf("performance counters unavailable (0x%x)", rc)
		}
		path, _ := windows.UTF16PtrFromString(`\GPU Engine(*)\Utilization Percentage`)
		var c uintptr
		if rc, _, _ := pPdhAddEnglishCounterW.Call(q, uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&c))); rc != 0 {
			pPdhCloseQuery.Call(q)
			return out, fmt.Errorf("this Windows has no GPU Engine counters (0x%x)", rc)
		}
		gpuTop.q, gpuTop.c = q, c
		pPdhCollectQueryData.Call(q) // the first sample only sets the baseline
		return out, nil
	}
	pPdhCollectQueryData.Call(gpuTop.q)
	var size, count uint32
	const fmtDouble, moreData = 0x00000200, 0x800007D2
	rc, _, _ := pPdhGetFormattedCounterAr.Call(gpuTop.c, fmtDouble, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), 0)
	if rc != moreData || size == 0 {
		return out, nil
	}
	buf := make([]byte, size)
	if rc, _, _ = pPdhGetFormattedCounterAr.Call(gpuTop.c, fmtDouble, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&buf[0]))); rc != 0 {
		return out, fmt.Errorf("GPU counters (0x%x)", rc)
	}
	// PDH_FMT_COUNTERVALUE_ITEM_W: name pointer, then status, padding and the double
	type item struct {
		name   *uint16
		status uint32
		_      uint32
		value  float64
	}
	// like Task Manager: per process, the busiest engine type (3D, video decode, copy...)
	per := map[int]map[string]float64{}
	for i := uint32(0); i < count; i++ {
		it := (*item)(unsafe.Pointer(&buf[uintptr(i)*unsafe.Sizeof(item{})]))
		if it.status > 1 || it.name == nil {
			continue
		}
		m := gpuInst.FindStringSubmatch(windows.UTF16PtrToString(it.name))
		if m == nil {
			continue
		}
		pid, _ := strconv.Atoi(m[1])
		if per[pid] == nil {
			per[pid] = map[string]float64{}
		}
		per[pid][strings.ToLower(m[2])] += it.value
	}
	for pid, e := range per {
		for _, v := range e {
			if v > out[pid] {
				out[pid] = v
			}
		}
	}
	return out, nil
}

func gpuStop() {
	gpuTop.Lock()
	if gpuTop.q != 0 {
		pPdhCloseQuery.Call(gpuTop.q)
		gpuTop.q, gpuTop.c = 0, 0
	}
	gpuTop.Unlock()
}

// ---- network: TCP extended statistics per connection ----

type tcpConn struct {
	pid  int
	v6   bool
	row  []byte // MIB_TCPROW or MIB_TCP6ROW, as the EStats calls take it
	in   float64
	out  float64
	seen bool
}

var netTop struct {
	sync.Mutex
	conns map[string]*tcpConn // enabled connections, by their addresses
	at    time.Time
}

const tcpEstatsData = 1 // TcpConnectionEstatsData

func tcpTable(af uintptr) []byte {
	var size uint32
	pGetExtendedTcpTable.Call(0, uintptr(unsafe.Pointer(&size)), 0, af, 4, 0) // TCP_TABLE_OWNER_PID_CONNECTIONS
	if size == 0 {
		return nil
	}
	buf := make([]byte, size+4096)
	size = uint32(len(buf))
	if rc, _, _ := pGetExtendedTcpTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, af, 4, 0); rc != 0 {
		return nil
	}
	return buf
}

// established TCP connections with their owner, as rows for the EStats calls
func tcpConns() map[string]*tcpConn {
	out := map[string]*tcpConn{}
	if b := tcpTable(2); len(b) >= 4 { // AF_INET: MIB_TCPROW_OWNER_PID, 24 bytes
		n := binary.LittleEndian.Uint32(b)
		for i := uint32(0); i < n && int(4+(i+1)*24) <= len(b); i++ {
			r := b[4+i*24 : 4+(i+1)*24]
			if binary.LittleEndian.Uint32(r) != 5 { // ESTABLISHED
				continue
			}
			k := fmt.Sprintf("4|%x", r[4:20])
			out[k] = &tcpConn{pid: int(binary.LittleEndian.Uint32(r[20:])), row: append([]byte(nil), r[:20]...)}
		}
	}
	if b := tcpTable(23); len(b) >= 4 { // AF_INET6: MIB_TCP6ROW_OWNER_PID, 56 bytes
		n := binary.LittleEndian.Uint32(b)
		for i := uint32(0); i < n && int(4+(i+1)*56) <= len(b); i++ {
			r := b[4+i*56 : 4+(i+1)*56]
			if binary.LittleEndian.Uint32(r[48:]) != 5 {
				continue
			}
			// MIB_TCP6ROW: state, local address, scope, port, remote address, scope, port
			row := make([]byte, 52)
			binary.LittleEndian.PutUint32(row, 5)
			copy(row[4:], r[0:24])
			copy(row[28:], r[24:48])
			out[fmt.Sprintf("6|%x", r[:48])] = &tcpConn{pid: int(binary.LittleEndian.Uint32(r[52:])), v6: true, row: row}
		}
	}
	return out
}

func (c *tcpConn) enable(on bool) bool {
	rw := []byte{0}
	if on {
		rw[0] = 1
	}
	p := pSetPerTcpConnEStats
	if c.v6 {
		p = pSetPerTcp6ConnEStats
	}
	rc, _, _ := p.Call(uintptr(unsafe.Pointer(&c.row[0])), tcpEstatsData, uintptr(unsafe.Pointer(&rw[0])), 0, 1, 0)
	return rc == 0
}

func (c *tcpConn) read() (float64, float64, bool) {
	rod := make([]byte, 96) // TCP_ESTATS_DATA_ROD_v0
	p := pGetPerTcpConnEStats
	if c.v6 {
		p = pGetPerTcp6ConnEStats
	}
	rc, _, _ := p.Call(uintptr(unsafe.Pointer(&c.row[0])), tcpEstatsData, 0, 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&rod[0])), 0, 96)
	if rc != 0 {
		return 0, 0, false
	}
	return float64(binary.LittleEndian.Uint64(rod[16:])), float64(binary.LittleEndian.Uint64(rod[0:])), true
}

var errNetAdmin = errors.New("network use per app needs Action Tunnel to run as a service (administrator)")

func netByPID() (map[int]float64, map[int]float64, error) {
	rx, tx := map[int]float64{}, map[int]float64{}
	netTop.Lock()
	defer netTop.Unlock()
	if netTop.conns == nil {
		netTop.conns = map[string]*tcpConn{}
	}
	now := time.Now()
	dt := now.Sub(netTop.at).Seconds()
	cur := tcpConns()
	enabled, failed := 0, 0
	for k, c := range cur {
		old := netTop.conns[k]
		if old == nil {
			// a new connection: start counting it now
			if !c.enable(true) {
				failed++
				continue
			}
			netTop.conns[k] = c
			old = c
		}
		enabled++
		in, out, ok := old.read()
		if !ok {
			continue
		}
		if old.seen && dt > 0.2 {
			if d := in - old.in; d > 0 {
				rx[old.pid] += d / dt
			}
			if d := out - old.out; d > 0 {
				tx[old.pid] += d / dt
			}
		}
		old.in, old.out, old.seen = in, out, true
	}
	for k := range netTop.conns {
		if cur[k] == nil {
			delete(netTop.conns, k) // closed
		}
	}
	netTop.at = now
	if enabled == 0 && failed > 0 {
		return rx, tx, errNetAdmin
	}
	return rx, tx, nil
}

func netStop() {
	netTop.Lock()
	for _, c := range netTop.conns {
		c.enable(false)
	}
	netTop.conns = nil
	netTop.Unlock()
}
