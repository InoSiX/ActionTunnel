//go:build windows

package main

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc/mgr"
)

var (
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	advapi32 = windows.NewLazySystemDLL("advapi32.dll")
	powrprof = windows.NewLazySystemDLL("powrprof.dll")
	iphlpapi = windows.NewLazySystemDLL("iphlpapi.dll")
	wtsapi32 = windows.NewLazySystemDLL("wtsapi32.dll")

	pGetSystemTimes        = kernel32.NewProc("GetSystemTimes")
	pGlobalMemoryStatusEx  = kernel32.NewProc("GlobalMemoryStatusEx")
	pGetLogicalDrives      = kernel32.NewProc("GetLogicalDrives")
	pGetDriveTypeW         = kernel32.NewProc("GetDriveTypeW")
	pGetDiskFreeSpaceExW   = kernel32.NewProc("GetDiskFreeSpaceExW")
	pGetTickCount64        = kernel32.NewProc("GetTickCount64")
	pK32GetProcessMemInfo  = kernel32.NewProc("K32GetProcessMemoryInfo")
	pSetThreadExecState    = kernel32.NewProc("SetThreadExecutionState")
	pGetSystemPowerStatus  = kernel32.NewProc("GetSystemPowerStatus")
	pGetOEMCP              = kernel32.NewProc("GetOEMCP")
	pLookupPrivilegeValueW = advapi32.NewProc("LookupPrivilegeValueW")
	pAdjustTokenPrivileges = advapi32.NewProc("AdjustTokenPrivileges")
	pSetSuspendState       = powrprof.NewProc("SetSuspendState")
	pGetIfTable            = iphlpapi.NewProc("GetIfTable")
	pGetIfTable2           = iphlpapi.NewProc("GetIfTable2")
	pFreeMibTable          = iphlpapi.NewProc("FreeMibTable")
	pWTSQuerySessionInfo   = wtsapi32.NewProc("WTSQuerySessionInformationW")
	pWTSLogoffSession      = wtsapi32.NewProc("WTSLogoffSession")
	pGetExtendedTcpTable   = iphlpapi.NewProc("GetExtendedTcpTable")
)

func ft(f windows.Filetime) uint64 { return uint64(f.HighDateTime)<<32 | uint64(f.LowDateTime) }

func defaultDataDir() string {
	if d := os.Getenv("ProgramData"); d != "" {
		return filepath.Join(d, "ActionTunnel")
	}
	return `C:\ProgramData\ActionTunnel`
}

func osName() string { return "windows" }

// ---------- DPAPI-protected vault key ----------

func protectKey(k []byte) ([]byte, error) {
	in := windows.DataBlob{Size: uint32(len(k)), Data: &k[0]}
	var out windows.DataBlob
	desc, _ := windows.UTF16PtrFromString("Action Tunnel vault key")
	if err := windows.CryptProtectData(&in, desc, nil, 0, nil, 0x4|0x1, &out); err != nil { // LOCAL_MACHINE | UI_FORBIDDEN
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte("DPAPI"), unsafe.Slice(out.Data, out.Size)...), nil
}

func unprotectKey(b []byte) ([]byte, error) {
	if len(b) < 6 || string(b[:5]) != "DPAPI" {
		return nil, errors.New("vault.key is not protected by Windows; it may have been planted. Move the data folder aside and set up again")
	}
	b = b[5:]
	in := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, 0x1, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte{}, unsafe.Slice(out.Data, out.Size)...), nil
}

func decodeConsole(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	cp, _, _ := pGetOEMCP.Call()
	n, err := windows.MultiByteToWideChar(uint32(cp), 0, &b[0], int32(len(b)), nil, 0)
	if err != nil || n == 0 {
		return string(b)
	}
	w := make([]uint16, n)
	windows.MultiByteToWideChar(uint32(cp), 0, &b[0], int32(len(b)), &w[0], n)
	return strings.ReplaceAll(string(utf16.Decode(w)), "\r\n", "\n")
}

func hideWindow(c *exec.Cmd) {
	if c.SysProcAttr == nil {
		c.SysProcAttr = &syscall.SysProcAttr{}
	}
	c.SysProcAttr.HideWindow = true
	c.SysProcAttr.CreationFlags |= 0x08000000 // CREATE_NO_WINDOW
}

// ps runs a PowerShell script and returns its output (UTF-8).
func ps(script string, timeout time.Duration) (string, error) {
	full := "$ProgressPreference='SilentlyContinue';[Console]::OutputEncoding=[Text.Encoding]::UTF8;" + script
	u := utf16.Encode([]rune(full))
	b := make([]byte, len(u)*2)
	for i, x := range u {
		binary.LittleEndian.PutUint16(b[i*2:], x)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c := exec.CommandContext(ctx, filepath.Join(os.Getenv("SystemRoot"), `System32\WindowsPowerShell\v1.0\powershell.exe`),
		"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-EncodedCommand", base64.StdEncoding.EncodeToString(b))
	hideWindow(c)
	out, err := c.Output()
	return strings.TrimSpace(strings.TrimPrefix(string(out), "\ufeff")), err
}

func psJSON(script string, timeout time.Duration, v any) error {
	out, err := ps(script, timeout)
	if err != nil && out == "" {
		return err
	}
	if out == "" {
		return nil
	}
	return json.Unmarshal([]byte(out), v)
}

// ---------- CPU, memory, disks ----------

func cpuName() string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	s, _, _ := k.GetStringValue("ProcessorNameString")
	return strings.TrimSpace(s)
}

func cpuTimes() (idle, total uint64, err error) {
	var i, k, u windows.Filetime
	r, _, e := pGetSystemTimes.Call(uintptr(unsafe.Pointer(&i)), uintptr(unsafe.Pointer(&k)), uintptr(unsafe.Pointer(&u)))
	if r == 0 {
		return 0, 0, e
	}
	return ft(i), ft(k) + ft(u), nil // kernel time includes idle
}

type sppi struct {
	Idle, Kernel, User, Dpc, Interrupt int64
	Count                              uint32
	_                                  uint32
}

func perCoreTimes() [][2]uint64 {
	n := runtime.NumCPU()
	buf := make([]sppi, n)
	var ret uint32
	if err := windows.NtQuerySystemInformation(8, unsafe.Pointer(&buf[0]), uint32(n)*uint32(unsafe.Sizeof(sppi{})), &ret); err != nil {
		return nil
	}
	out := make([][2]uint64, 0, n)
	for i := 0; i < int(ret)/int(unsafe.Sizeof(sppi{})); i++ {
		out = append(out, [2]uint64{uint64(buf[i].Idle), uint64(buf[i].Kernel + buf[i].User)})
	}
	return out
}

type memStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

func memStatus() memStatusEx {
	var m memStatusEx
	m.Length = uint32(unsafe.Sizeof(m))
	pGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m)))
	return m
}

func memInfo() (total, used uint64) {
	m := memStatus()
	return m.TotalPhys, m.TotalPhys - m.AvailPhys
}

func memExtra() map[string]any {
	m := memStatus()
	return map[string]any{"available": m.AvailPhys, "commitUsed": m.TotalPageFile - m.AvailPageFile, "commitLimit": m.TotalPageFile,
		"pageFile": m.TotalPageFile - m.TotalPhys}
}

func diskList() []Disk {
	out := []Disk{}
	mask, _, _ := pGetLogicalDrives.Call()
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		rp, _ := windows.UTF16PtrFromString(root)
		if t, _, _ := pGetDriveTypeW.Call(uintptr(unsafe.Pointer(rp))); t != 3 {
			continue
		}
		var avail, total, free uint64
		if r, _, _ := pGetDiskFreeSpaceExW.Call(uintptr(unsafe.Pointer(rp)), uintptr(unsafe.Pointer(&avail)), uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&free))); r == 0 || total == 0 {
			continue
		}
		label := make([]uint16, 261)
		fs := make([]uint16, 261)
		windows.GetVolumeInformation(rp, &label[0], 261, nil, nil, nil, &fs[0], 261)
		out = append(out, Disk{Name: root[:2], Label: windows.UTF16ToString(label), FS: windows.UTF16ToString(fs), Total: total, Free: avail})
	}
	return out
}

func diskIO() map[string][2]uint64 { return nil } // read/write rates come from the sensor helper

func diskFree(p string) (uint64, bool) {
	rp, _ := windows.UTF16PtrFromString(p)
	var avail, total, free uint64
	if r, _, _ := pGetDiskFreeSpaceExW.Call(uintptr(unsafe.Pointer(rp)), uintptr(unsafe.Pointer(&avail)), uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&free))); r == 0 {
		return 0, false
	}
	return avail, true
}

// diskSpace: the size of the volume that holds p, and what is free on it (0.6.6).
func diskSpace(p string) (total, free uint64, ok bool) {
	rp, _ := windows.UTF16PtrFromString(p)
	var avail, tot, fr uint64
	if r, _, _ := pGetDiskFreeSpaceExW.Call(uintptr(unsafe.Pointer(rp)), uintptr(unsafe.Pointer(&avail)), uintptr(unsafe.Pointer(&tot)), uintptr(unsafe.Pointer(&fr))); r == 0 {
		return 0, 0, false
	}
	return tot, avail, true
}

func uptimeSec() uint64 {
	r, _, _ := pGetTickCount64.Call()
	return uint64(r) / 1000
}

type mibIfRow2 struct {
	InterfaceLuid               uint64
	InterfaceIndex              uint32
	InterfaceGuid               windows.GUID
	Alias                       [257]uint16
	Description                 [257]uint16
	PhysicalAddressLength       uint32
	PhysicalAddress             [32]byte
	PermanentPhysicalAddress    [32]byte
	Mtu                         uint32
	Type                        uint32
	TunnelType                  uint32
	MediaType                   uint32
	PhysicalMediumType          uint32
	AccessType                  uint32
	DirectionType               uint32
	InterfaceAndOperStatusFlags byte
	_                           [3]byte
	OperStatus                  uint32
	AdminStatus                 uint32
	MediaConnectState           uint32
	NetworkGuid                 windows.GUID
	ConnectionType              uint32
	_                           uint32
	TransmitLinkSpeed           uint64
	ReceiveLinkSpeed            uint64
	InOctets                    uint64
	InUcastPkts                 uint64
	InNUcastPkts                uint64
	InDiscards                  uint64
	InErrors                    uint64
	InUnknownProtos             uint64
	InUcastOctets               uint64
	InMulticastOctets           uint64
	InBroadcastOctets           uint64
	OutOctets                   uint64
	OutUcastPkts                uint64
	OutNUcastPkts               uint64
	OutDiscards                 uint64
	OutErrors                   uint64
	OutUcastOctets              uint64
	OutMulticastOctets          uint64
	OutBroadcastOctets          uint64
	OutQLen                     uint64
}

type mibIfTable2 struct {
	NumEntries uint32
	_          uint32
	Table      [1]mibIfRow2
}

// netAdapters reads per-adapter 64-bit byte counters from GetIfTable2 (falling back to 32-bit GetIfTable).
func netAdapters() []AdapterStat {
	names := map[string]string{}
	if ifs, err := net.Interfaces(); err == nil {
		for _, i := range ifs {
			if len(i.HardwareAddr) == 6 && i.Flags&net.FlagUp != 0 {
				names[i.HardwareAddr.String()] = i.Name
			}
		}
	}
	if pGetIfTable2.Find() == nil && pFreeMibTable.Find() == nil {
		var tbl *mibIfTable2
		if r, _, _ := pGetIfTable2.Call(uintptr(unsafe.Pointer(&tbl))); r == 0 && tbl != nil {
			defer pFreeMibTable.Call(uintptr(unsafe.Pointer(tbl)))
			best := map[string]AdapterStat{}
			rows := unsafe.Slice(&tbl.Table[0], tbl.NumEntries)
			for i := range rows {
				row := &rows[i]
				if (row.Type != 6 && row.Type != 71) || row.PhysicalAddressLength != 6 {
					continue
				}
				mac := net.HardwareAddr(row.PhysicalAddress[:6]).String()
				name, ok := names[mac]
				if !ok {
					continue
				}
				speed := row.ReceiveLinkSpeed
				if speed == 0 || speed == ^uint64(0) {
					speed = row.TransmitLinkSpeed
				}
				if speed == ^uint64(0) {
					speed = 0
				}
				a := AdapterStat{Name: name, RX: row.InOctets, TX: row.OutOctets, Speed: speed, Up: row.OperStatus == 1}
				if row.Type == 71 {
					a.WiFi = "Wi-Fi"
				}
				if cur, ok := best[mac]; !ok || a.RX+a.TX > cur.RX+cur.TX {
					best[mac] = a
				}
			}
			out := make([]AdapterStat, 0, len(best))
			for _, a := range best {
				out = append(out, a)
			}
			sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
			return out
		}
	}
	var size uint32
	pGetIfTable.Call(0, uintptr(unsafe.Pointer(&size)), 0)
	if size == 0 {
		return nil
	}
	buf := make([]byte, size)
	if r, _, _ := pGetIfTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0); r != 0 {
		return nil
	}
	if len(buf) < 4 {
		return nil
	}
	n := binary.LittleEndian.Uint32(buf[0:4])
	best := map[string]AdapterStat{}
	for k := uint32(0); k < n; k++ {
		off := 4 + uint64(k)*860
		if off+860 > uint64(len(buf)) {
			break
		}
		row := buf[off:]
		typ := binary.LittleEndian.Uint32(row[516:])
		speed := binary.LittleEndian.Uint32(row[524:])
		alen := binary.LittleEndian.Uint32(row[528:])
		oper := binary.LittleEndian.Uint32(row[544:])
		if (typ != 6 && typ != 71) || alen != 6 {
			continue
		}
		mac := net.HardwareAddr(row[532:538]).String()
		name, ok := names[mac]
		if !ok {
			continue
		}
		a := AdapterStat{Name: name, RX: uint64(binary.LittleEndian.Uint32(row[552:])), TX: uint64(binary.LittleEndian.Uint32(row[576:])),
			Speed: uint64(speed), Up: oper == 5}
		if typ == 71 {
			a.WiFi = "Wi-Fi"
		}
		if cur, ok := best[mac]; !ok || a.RX+a.TX > cur.RX+cur.TX {
			best[mac] = a
		}
	}
	out := []AdapterStat{}
	for _, a := range best {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func sensors() []Sensor { return nil } // from ActionTunnel.Sensors.exe

func physDisks() []PhysDisk {
	var raw any
	psJSON(`$o=@();Get-PhysicalDisk | ForEach-Object { $r=$null; try { $r = $_ | Get-StorageReliabilityCounter -ErrorAction Stop } catch {};
 $o += [pscustomobject]@{Name=$_.FriendlyName;Media=[string]$_.MediaType;Size=[uint64]$_.Size;Health=[string]$_.HealthStatus;Op=[string]($_.OperationalStatus -join ',');
 Temp=$(if($r){$r.Temperature}else{0});Wear=$(if($r){$r.Wear}else{0});Hours=$(if($r){$r.PowerOnHours}else{0})} }; ConvertTo-Json @($o) -Compress`, 40*time.Second, &raw)
	b, _ := json.Marshal(raw)
	var l []struct {
		Name, Media, Health, Op string
		Size                    uint64
		Temp, Wear, Hours       float64
	}
	json.Unmarshal(b, &l)
	out := []PhysDisk{}
	for _, d := range l {
		h := map[string]string{"Healthy": "healthy", "Warning": "warning", "Unhealthy": "failing"}[d.Health]
		if h == "" {
			h = "unknown"
		}
		out = append(out, PhysDisk{Name: d.Name, Media: d.Media, Size: d.Size, Health: h, Temp: d.Temp, Wear: d.Wear, Hours: d.Hours, Detail: d.Op})
	}
	return out
}

type systemPowerStatus struct {
	ACLine, Flag, Percent, Saver byte
	Life, Full                   uint32
}

func systemInfo() map[string]any {
	out := map[string]any{}
	pending := false
	for _, k := range []string{`SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\RebootPending`, `SOFTWARE\Microsoft\Windows\CurrentVersion\WindowsUpdate\Auto Update\RebootRequired`} {
		if kk, err := registry.OpenKey(registry.LOCAL_MACHINE, k, registry.QUERY_VALUE); err == nil {
			kk.Close()
			pending = true
		}
	}
	out["rebootPending"] = pending
	out["users"] = sessionUsers()
	var ps systemPowerStatus
	if r, _, _ := pGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&ps))); r != 0 && ps.Flag != 128 && ps.Percent <= 100 {
		out["battery"] = map[string]any{"percent": ps.Percent, "ac": ps.ACLine == 1}
	}
	return out
}

type sessUser struct {
	Session int    `json:"session"`
	User    string `json:"user"`
	State   string `json:"state"`
}

func sessionUsers() []sessUser {
	var p *windows.WTS_SESSION_INFO
	var n uint32
	if windows.WTSEnumerateSessions(0, 0, 1, &p, &n) != nil {
		return nil
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(p)))
	out := []sessUser{}
	for _, s := range unsafe.Slice(p, n) {
		var buf *uint16
		var l uint32
		if r, _, _ := pWTSQuerySessionInfo.Call(0, uintptr(s.SessionID), 5, uintptr(unsafe.Pointer(&buf)), uintptr(unsafe.Pointer(&l))); r != 0 && buf != nil {
			u := windows.UTF16PtrToString(buf)
			windows.WTSFreeMemory(uintptr(unsafe.Pointer(buf)))
			if u != "" {
				st := map[uint32]string{0: "active", 1: "connected", 4: "disconnected"}[s.State]
				out = append(out, sessUser{int(s.SessionID), u, st})
			}
		}
	}
	return out
}

// ---------- processes ----------

type procMemCounters struct {
	Cb                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

// procDiskBytes is what each process has moved to and from disk. Windows answers only an
// administrator or the service; otherwise the Disk column stays empty.
func procDiskBytes() map[int]uint64 {
	const systemFullProcessInformation = 148
	if unsafe.Sizeof(uintptr(0)) != 8 {
		return nil
	}
	size := uint32(1 << 20)
	for range 5 {
		buf := make([]byte, size)
		var need uint32
		err := windows.NtQuerySystemInformation(systemFullProcessInformation, unsafe.Pointer(&buf[0]), size, &need)
		if err == nil {
			return parseProcDisk(buf)
		}
		if err != windows.STATUS_INFO_LENGTH_MISMATCH {
			break
		}
		size = max(need, size) + 1<<18
	}
	return nil
}

var userCache sync.Map // pid|created -> user

func procUser(h windows.Handle, key string) string {
	if v, ok := userCache.Load(key); ok {
		return v.(string)
	}
	var t windows.Token
	if windows.OpenProcessToken(h, windows.TOKEN_QUERY, &t) != nil {
		return ""
	}
	defer t.Close()
	tu, err := t.GetTokenUser()
	if err != nil {
		return ""
	}
	acc, _, _, err := tu.User.Sid.LookupAccount("")
	if err != nil {
		return ""
	}
	userCache.Store(key, acc)
	return acc
}

var prioNames = map[uint32]string{0x40: "idle", 0x4000: "below", 0x20: "normal", 0x8000: "above", 0x80: "high", 0x100: "realtime"}

func procList() []Proc {
	out := []Proc{}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return out
	}
	defer windows.CloseHandle(snap)
	seen := make(map[string]struct{}, 256)
	disk := procDiskBytes()
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		p := Proc{PID: int(e.ProcessID), PPID: int(e.ParentProcessID), Name: windows.UTF16ToString(e.ExeFile[:]), Threads: int(e.Threads), IOBytes: disk[int(e.ProcessID)]}
		if e.ProcessID == 0 {
			p.Name = "System Idle Process"
		}
		var sid uint32
		if windows.ProcessIdToSessionId(e.ProcessID, &sid) == nil {
			p.Session = int(sid)
		}
		if h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, e.ProcessID); err == nil {
			var c, x, k, u windows.Filetime
			if windows.GetProcessTimes(h, &c, &x, &k, &u) == nil {
				p.CPUSec = float64(ft(k)+ft(u)) / 1e7
			}
			var m procMemCounters
			m.Cb = uint32(unsafe.Sizeof(m))
			if r, _, _ := pK32GetProcessMemInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&m)), uintptr(m.Cb)); r != 0 {
				p.Mem = uint64(m.WorkingSetSize)
			}
			if pc, err := windows.GetPriorityClass(h); err == nil {
				p.Prio = prioNames[pc]
			}
			key := fmt.Sprintf("%d|%d", e.ProcessID, ft(c))
			seen[key] = struct{}{}
			p.User = procUser(h, key)
			windows.CloseHandle(h)
		}
		out = append(out, p)
	}
	userCache.Range(func(k, _ any) bool {
		if ks, ok := k.(string); ok {
			if _, alive := seen[ks]; !alive {
				userCache.Delete(k)
			}
		}
		return true
	})
	return out
}

func killProc(pid int) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.TerminateProcess(h, 1)
}

func procCmdline(pid int) (string, string, error) {
	var r struct{ ExecutablePath, CommandLine string }
	if err := psJSON(fmt.Sprintf(`Get-CimInstance Win32_Process -Filter "ProcessId=%d" | Select-Object ExecutablePath,CommandLine | ConvertTo-Json -Compress`, pid), 20*time.Second, &r); err != nil {
		return "", "", err
	}
	return r.ExecutablePath, r.CommandLine, nil
}

func startDetached(exe, cmd string) error {
	c := exec.Command(exe)
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: cmd, CreationFlags: 0x00000008 | 0x00000200} // DETACHED_PROCESS | NEW_PROCESS_GROUP
	return c.Start()
}

func setPriority(pid int, level string) error {
	m := map[string]uint32{"idle": 0x40, "below": 0x4000, "normal": 0x20, "above": 0x8000, "high": 0x80}
	pc, ok := m[level]
	if !ok {
		return errors.New("unknown priority (realtime is not allowed remotely)")
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_INFORMATION, false, uint32(pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.SetPriorityClass(h, pc)
}

// ---------- services ----------

var svcStates = map[uint32]string{1: "stopped", 2: "starting", 3: "stopping", 4: "running", 5: "continuing", 6: "pausing", 7: "paused"}

func listServices() ([]Svc, error) {
	m, err := mgr.Connect()
	if err != nil {
		return nil, err
	}
	defer m.Disconnect()
	names, err := m.ListServices()
	if err != nil {
		return nil, err
	}
	out := []Svc{}
	for _, n := range names {
		s, err := m.OpenService(n)
		if err != nil {
			continue
		}
		cfg, err := s.Config()
		if err != nil || cfg.ServiceType&(windows.SERVICE_WIN32_OWN_PROCESS|windows.SERVICE_WIN32_SHARE_PROCESS) == 0 {
			s.Close()
			continue
		}
		st, _ := s.Query()
		start := map[uint32]string{0: "boot", 1: "system", 2: "auto", 3: "manual", 4: "disabled"}[cfg.StartType]
		if start == "auto" && cfg.DelayedAutoStart {
			start = "delayed"
		}
		out = append(out, Svc{Name: n, Display: cfg.DisplayName, State: svcStates[uint32(st.State)], Start: start, PID: int(st.ProcessId), Desc: cfg.Description,
			Path: cfg.BinaryPathName, OS: isWindowsOwn(cfg.BinaryPathName)})
		s.Close()
	}
	return out, nil
}

func serviceAction(name, action, startType string) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return err
	}
	defer s.Close()
	stop := func() error {
		st, err := s.Control(1) // SERVICE_CONTROL_STOP
		if err != nil {
			return err
		}
		for i := 0; i < 60 && st.State != 1; i++ {
			time.Sleep(500 * time.Millisecond)
			if st, err = s.Query(); err != nil {
				return err
			}
		}
		return nil
	}
	switch action {
	case "start":
		return s.Start()
	case "stop":
		return stop()
	case "restart":
		if strings.EqualFold(name, "ActionTunnel") {
			go func() { time.Sleep(time.Second); os.Exit(1) }() // recovery settings start it again
			return nil
		}
		if err := stop(); err != nil {
			return err
		}
		return s.Start()
	case "startType":
		cfg, err := s.Config()
		if err != nil {
			return err
		}
		switch startType {
		case "auto":
			cfg.StartType, cfg.DelayedAutoStart = 2, false
		case "delayed":
			cfg.StartType, cfg.DelayedAutoStart = 2, true
		case "manual":
			cfg.StartType, cfg.DelayedAutoStart = 3, false
		case "disabled":
			cfg.StartType, cfg.DelayedAutoStart = 4, false
		default:
			return errors.New("unknown start type")
		}
		return s.UpdateConfig(cfg)
	}
	return errors.New("unknown action")
}

// serviceExe is the program file in a service's command line.
func serviceExe(cmd string) string {
	cmd = strings.TrimSpace(cmd)
	if strings.HasPrefix(cmd, `"`) {
		p, _, _ := strings.Cut(cmd[1:], `"`)
		cmd = p
	} else if i := strings.Index(strings.ToLower(cmd), ".exe"); i >= 0 {
		cmd = cmd[:i+4]
	}
	cmd = strings.TrimPrefix(cmd, `\??\`)
	if low := strings.ToLower(cmd); strings.HasPrefix(low, `\systemroot\`) {
		cmd = os.Getenv("SystemRoot") + cmd[len(`\SystemRoot`):]
	}
	if s, err := registry.ExpandString(cmd); err == nil {
		cmd = s
	}
	return cmd
}

var windowsOwn sync.Map // program path -> bool

// isWindowsOwn tells Microsoft's services from added ones by the program's company name, as
// System Configuration's "Hide all Microsoft services" does.
func isWindowsOwn(cmd string) bool {
	exe := serviceExe(cmd)
	if v, ok := windowsOwn.Load(exe); ok {
		return v.(bool)
	}
	company := fileCompany(exe)
	own := strings.Contains(company, "Microsoft")
	if company == "" { // no version information: go by where it lives
		own = strings.HasPrefix(strings.ToLower(exe), strings.ToLower(os.Getenv("SystemRoot")+`\`))
	}
	windowsOwn.Store(exe, own)
	return own
}

func fileCompany(path string) string {
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || size == 0 {
		return ""
	}
	buf := make([]byte, size)
	if windows.GetFileVersionInfo(path, 0, size, unsafe.Pointer(&buf[0])) != nil {
		return ""
	}
	var p unsafe.Pointer
	var n uint32
	if windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\VarFileInfo\Translation`, unsafe.Pointer(&p), &n) != nil || n < 4 {
		return ""
	}
	lang := (*[2]uint16)(p)
	key := fmt.Sprintf(`\StringFileInfo\%04x%04x\CompanyName`, lang[0], lang[1])
	if windows.VerQueryValue(unsafe.Pointer(&buf[0]), key, unsafe.Pointer(&p), &n) != nil || n == 0 {
		return ""
	}
	return windows.UTF16PtrToString((*uint16)(p))
}

// ---------- startup apps ----------

func startupOSName() string { return "Windows" }

// startupServices lists services as startup entries: every one set to start by itself, and
// added ones that are switched off, so they can be switched back on.
func startupServices() []StartupItem {
	l, err := listServices()
	if err != nil {
		return nil
	}
	out := []StartupItem{}
	for _, s := range l {
		on := s.Start == "auto" || s.Start == "delayed"
		if !on && (s.OS || (s.Start != "manual" && s.Start != "disabled")) {
			continue
		}
		out = append(out, StartupItem{ID: "svc|" + s.Name, Name: s.Display, Command: s.Path, Source: "Service", Scope: "All users",
			Enabled: on, OS: s.OS, Locked: strings.EqualFold(s.Name, "ActionTunnel")})
	}
	return out
}

// startupFolders maps each Startup folder to its user ("" for all users).
func startupFolders() map[string]string {
	folders := map[string]string{filepath.Join(os.Getenv("ProgramData"), `Microsoft\Windows\Start Menu\Programs\StartUp`): ""}
	if users, err := filepath.Glob(filepath.Join(os.Getenv("SystemDrive")+`\`, "Users", "*")); err == nil {
		for _, u := range users {
			folders[filepath.Join(u, `AppData\Roaming\Microsoft\Windows\Start Menu\Programs\Startup`)] = filepath.Base(u)
		}
	}
	return folders
}

var runKeys = []struct{ path, approved string }{
	{`SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, `SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`},
	{`SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Run`, `SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run32`},
}

func approvedState(root registry.Key, key, name string) bool {
	k, err := registry.OpenKey(root, key, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer k.Close()
	b, _, err := k.GetBinaryValue(name)
	if err != nil || len(b) == 0 {
		return true
	}
	return b[0]%2 == 0
}

func userHives() map[string]string {
	out := map[string]string{"": ""}
	k, err := registry.OpenKey(registry.USERS, "", registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return out
	}
	defer k.Close()
	names, _ := k.ReadSubKeyNames(-1)
	for _, n := range names {
		if strings.HasPrefix(n, "S-1-5-21-") && !strings.HasSuffix(n, "_Classes") {
			name := n
			if sid, err := windows.StringToSid(n); err == nil {
				if acc, _, _, err := sid.LookupAccount(""); err == nil {
					name = acc
				}
			}
			out[n] = name
		}
	}
	return out
}

func listStartup() []StartupItem {
	out := []StartupItem{}
	for sid, uname := range userHives() {
		root, prefix, scope := registry.LOCAL_MACHINE, "", "All users"
		if sid != "" {
			root, prefix, scope = registry.USERS, sid+`\`, uname
		}
		for _, rk := range runKeys {
			k, err := registry.OpenKey(root, prefix+rk.path, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			vals, _ := k.ReadValueNames(-1)
			for _, v := range vals {
				cmd, _, _ := k.GetStringValue(v)
				out = append(out, StartupItem{ID: "reg|" + sid + "|" + rk.approved + "|" + v, Name: v, Command: cmd, Source: "Registry", Scope: scope,
					Enabled: approvedState(root, prefix+rk.approved, v)})
			}
			k.Close()
		}
	}
	// Startup folders
	for dir, user := range startupFolders() {
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			if strings.EqualFold(e.Name(), "desktop.ini") {
				continue
			}
			scope := "All users"
			if user != "" {
				scope = user
			}
			// a switched-off entry keeps its file, renamed to *.disabled
			name, off := strings.CutSuffix(e.Name(), ".disabled")
			out = append(out, StartupItem{ID: "folder|" + filepath.Join(dir, e.Name()), Name: strings.TrimSuffix(name, filepath.Ext(name)),
				Command: filepath.Join(dir, e.Name()), Source: "Startup folder", Scope: scope, Enabled: !off})
		}
	}
	// scheduled tasks that run at sign-in
	var tasks []struct{ TaskName, TaskPath, State, Exec string }
	var raw any
	psJSON(`ConvertTo-Json -Compress @(Get-ScheduledTask | Where-Object { $_.Triggers | Where-Object { $_.CimClass.CimClassName -eq 'MSFT_TaskLogonTrigger' } } | Where-Object { $_.TaskPath -notlike '\Microsoft\*' } | ForEach-Object { [pscustomobject]@{TaskName=$_.TaskName;TaskPath=$_.TaskPath;State=[string]$_.State;Exec=[string]($_.Actions | Select-Object -First 1).Execute} })`, 40*time.Second, &raw)
	b, _ := json.Marshal(raw)
	json.Unmarshal(b, &tasks)
	for _, t := range tasks {
		out = append(out, StartupItem{ID: "task|" + t.TaskPath + "|" + t.TaskName, Name: t.TaskName, Command: t.Exec, Source: "Scheduled task", Scope: t.TaskPath, Enabled: t.State != "Disabled"})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func startupAction(id string, enable bool) error {
	parts := strings.Split(id, "|")
	switch parts[0] {
	case "svc":
		if len(parts) != 2 || strings.EqualFold(parts[1], "ActionTunnel") {
			return errors.New("this service cannot be switched here")
		}
		m, err := mgr.Connect()
		if err != nil {
			return err
		}
		defer m.Disconnect()
		s, err := m.OpenService(parts[1])
		if err != nil {
			return err
		}
		defer s.Close()
		cfg, err := s.Config()
		if err != nil {
			return err
		}
		cfg.StartType = 3 // manual; the delayed-start mark is kept for switching it back
		if enable {
			cfg.StartType = 2
		}
		return s.UpdateConfig(cfg)
	case "reg":
		if len(parts) != 4 {
			return errors.New("bad id")
		}
		root, prefix := registry.LOCAL_MACHINE, ""
		if parts[1] != "" {
			root, prefix = registry.USERS, parts[1]+`\`
		}
		k, _, err := registry.CreateKey(root, prefix+parts[2], registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer k.Close()
		v := make([]byte, 12)
		v[0] = 2
		if !enable {
			v[0] = 3
			binary.LittleEndian.PutUint64(v[4:], uint64(time.Now().UnixNano()/100+116444736000000000))
		}
		return k.SetBinaryValue(parts[3], v)
	case "folder":
		p := filepath.Clean(parts[1])
		in := false
		for dir := range startupFolders() {
			in = in || strings.EqualFold(filepath.Dir(p), dir)
		}
		if !in {
			return errors.New("bad id")
		}
		if !enable {
			return os.Rename(p, strings.TrimSuffix(p, ".disabled")+".disabled")
		}
		return os.Rename(p, strings.TrimSuffix(p, ".disabled"))
	case "task":
		if len(parts) != 3 {
			return errors.New("bad id")
		}
		verb := "Disable-ScheduledTask"
		if enable {
			verb = "Enable-ScheduledTask"
		}
		_, err := ps(verb+" -TaskPath "+psQuote(parts[1])+" -TaskName "+psQuote(parts[2])+" | Out-Null", 30*time.Second)
		return err
	}
	return errors.New("bad id")
}

// ---------- power ----------

type luid struct {
	Low  uint32
	High int32
}

type tokenPrivileges struct {
	Count uint32
	Luid  luid
	Attrs uint32
}

func enablePrivilege(name string) {
	proc := windows.CurrentProcess()
	var tok windows.Token
	if windows.OpenProcessToken(proc, windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &tok) != nil {
		return
	}
	defer tok.Close()
	n, _ := windows.UTF16PtrFromString(name)
	tp := tokenPrivileges{Count: 1, Attrs: 2}
	if r, _, _ := pLookupPrivilegeValueW.Call(0, uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(&tp.Luid))); r == 0 {
		return
	}
	pAdjustTokenPrivileges.Call(uintptr(tok), 0, uintptr(unsafe.Pointer(&tp)), 0, 0, 0)
}

func powerAction(a string, warn int, force bool) error {
	sys := filepath.Join(os.Getenv("SystemRoot"), "System32")
	shut := func(flag string) error {
		args := []string{flag, "/t", strconv.Itoa(warn), "/c", "Action Tunnel: requested remotely", "/d", "p:0:0"}
		if force {
			args = append(args, "/f")
		}
		out, err := exec.Command(filepath.Join(sys, "shutdown.exe"), args...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("%v: %s", err, decodeConsole(out))
		}
		return nil
	}
	switch a {
	case "sleep", "hibernate":
		enablePrivilege("SeShutdownPrivilege")
		hib := uintptr(0)
		if a == "hibernate" {
			hib = 1
		}
		if r, _, e := pSetSuspendState.Call(hib, 0, 0); r == 0 {
			return fmt.Errorf("Windows refused to %s: %v", a, e)
		}
		return nil
	case "shutdown":
		return shut("/s")
	case "restart":
		return shut("/r")
	case "signout":
		s := windows.WTSGetActiveConsoleSessionId()
		if s == 0xFFFFFFFF {
			return errors.New("nobody is signed in at the console")
		}
		if r, _, e := pWTSLogoffSession.Call(0, uintptr(s), 0); r == 0 {
			return e
		}
		return nil
	case "lock", "displayoff":
		return errors.New("needs the tray app in the signed-in session")
	}
	return errors.New("unknown action")
}

func cancelPower() {
	exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "shutdown.exe"), "/a").Run()
}

var awakeCh = make(chan bool, 1)
var awakeOnce sync.Once

// keepAwake holds ES_SYSTEM_REQUIRED from one locked OS thread.
func keepAwake(on bool) {
	awakeOnce.Do(func() {
		go func() {
			runtime.LockOSThread()
			for v := range awakeCh {
				if v {
					pSetThreadExecState.Call(0x80000000 | 0x00000001) // ES_CONTINUOUS | ES_SYSTEM_REQUIRED
				} else {
					pSetThreadExecState.Call(0x80000000)
				}
			}
		}()
	})
	awakeCh <- on
}

// ---------- Wake-on-LAN readiness ----------

func wolReadiness() WolReport {
	r := WolReport{FastStartup: "unknown", Firmware: "Check manually"}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Power`, registry.QUERY_VALUE); err == nil {
		v, _, err := k.GetIntegerValue("HiberbootEnabled")
		k.Close()
		if err == nil {
			r.FastStartup = map[bool]string{true: "on", false: "off"}[v == 1]
		}
	}
	var raw struct {
		Adapters []struct {
			Name, Mac, Media, Desc, Status string
			Magic                          string
		}
		Armed      []string
		Avail      string
		LastWake   string
		WakeTimers string
	}
	psJSON(`$a=@(Get-NetAdapter -Physical -ErrorAction SilentlyContinue | ForEach-Object { $pm = Get-NetAdapterPowerManagement -Name $_.Name -ErrorAction SilentlyContinue;
 [pscustomobject]@{Name=$_.Name;Mac=$_.MacAddress;Media=[string]$_.MediaType;Desc=$_.InterfaceDescription;Status=[string]$_.Status;Magic=$(if($pm){[string]$pm.WakeOnMagicPacket}else{''})} });
 $w=@(powercfg /devicequery wake_armed); $v=(powercfg /a | Out-String);
 $lw=(powercfg /lastwake | Out-String); $wt=(powercfg /query SCHEME_CURRENT SUB_SLEEP BD3B718A-0680-4D9D-8AB2-E1D2B4AC806D | Out-String);
 [pscustomobject]@{Adapters=$a;Armed=$w;Avail=$v;LastWake=$lw;WakeTimers=$wt} | ConvertTo-Json -Compress -Depth 4`, 40*time.Second, &raw)
	armed := strings.ToLower(strings.Join(raw.Armed, "\n"))
	for _, ad := range raw.Adapters {
		w := WolAdapter{Name: ad.Name, MAC: strings.ToLower(strings.ReplaceAll(ad.Mac, "-", ":")), Wired: strings.Contains(ad.Media, "802.3"), Up: ad.Status == "Up",
			Magic: map[string]string{"Enabled": "on", "Disabled": "off"}[ad.Magic], AllowWak: "off"}
		if w.Magic == "" {
			w.Magic = "unknown"
		}
		if strings.Contains(armed, strings.ToLower(ad.Desc)) {
			w.AllowWak = "on"
		}
		r.Adapters = append(r.Adapters, w)
	}
	av := raw.Avail
	if i := strings.Index(av, "not available"); i > 0 {
		av = av[:i] // only the "available" part of powercfg /a (English systems)
	}
	r.ModernStandby = strings.Contains(av, "S0 Low Power Idle")
	r.Hibernate = strings.Contains(av, "Hibernate")
	r.LastWake = parseLastWake(raw.LastWake, r.Adapters)
	r.LastWake.Raw = wakeWin(raw.LastWake)
	r.WakeTimers = parseWakeTimers(raw.WakeTimers)
	finishWolReport(&r)
	return r
}

func applyWakeTimers(allow bool) error {
	val := "0"
	if allow {
		val = "1"
	}
	if err := exec.Command("powercfg", "/setacvalueindex", "SCHEME_CURRENT", "SUB_SLEEP", "BD3B718A-0680-4D9D-8AB2-E1D2B4AC806D", val).Run(); err != nil {
		return err
	}
	_ = exec.Command("powercfg", "/setdcvalueindex", "SCHEME_CURRENT", "SUB_SLEEP", "BD3B718A-0680-4D9D-8AB2-E1D2B4AC806D", val).Run()
	return exec.Command("powercfg", "/setactive", "SCHEME_CURRENT").Run()
}

func wolFix(what string) error {
	switch what {
	case "faststartup":
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Power`, registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer k.Close()
		return k.SetDWordValue("HiberbootEnabled", 0)
	case "adapter":
		_, err := ps(`Get-NetAdapter -Physical | Where-Object { $_.MediaType -eq '802.3' } | ForEach-Object {
 Set-NetAdapterPowerManagement -Name $_.Name -WakeOnMagicPacket Enabled -ErrorAction SilentlyContinue;
 Set-NetAdapterAdvancedProperty -Name $_.Name -DisplayName 'Wake on Magic Packet' -DisplayValue 'Enabled' -ErrorAction SilentlyContinue;
 Set-NetAdapterAdvancedProperty -Name $_.Name -DisplayName 'Shutdown Wake-On-Lan' -DisplayValue 'Enabled' -ErrorAction SilentlyContinue;
 powercfg /deviceenablewake "$($_.InterfaceDescription)" | Out-Null }`, 60*time.Second)
		return err
	}
	return errors.New("unknown fix")
}

func wolDiag() WolDiagReport {
	rep := WolDiagReport{
		Readiness: wolReadiness(),
		Bios: WolBiosInfo{
			Note: "Windows does not expose raw BIOS/UEFI setup toggles (such as Power on by PCI-E or ErP); verify those in firmware setup if wake from S5/off fails.",
		},
	}
	rep.Bios.FastStartup = rep.Readiness.FastStartup

	var raw struct {
		Adapters []struct {
			Name, Desc, Mac, Media, Status, LinkSpeed string
			Magic, Pattern, SleepOnDisc               string
			Adv                                       []struct {
				DisplayName, DisplayValue, RegistryKeyword string
			}
		}
		Armed         []string
		Avail         string
		WakeTimersOut string
		Bios          struct {
			Manufacturer, Version, ReleaseDate, Board string
		}
		Tasks []struct {
			TaskName, TaskPath, State, Author, Description, NextRun, LastRun, Action string
		}
	}

	psJSON(`$a=@(Get-NetAdapter -Physical -ErrorAction SilentlyContinue | ForEach-Object {
 $n=$_.Name; $pm=Get-NetAdapterPowerManagement -Name $n -ErrorAction SilentlyContinue;
 $adv=@(Get-NetAdapterAdvancedProperty -Name $n -ErrorAction SilentlyContinue | Where-Object { $_.DisplayName -match 'Wake|WoL|Magic|Pattern|Shutdown|Link|PME|Energy|EEE|Green' -or $_.RegistryKeyword -match 'Wake|EEE' } | ForEach-Object {
  [pscustomobject]@{DisplayName=[string]$_.DisplayName;DisplayValue=[string]$_.DisplayValue;RegistryKeyword=[string]$_.RegistryKeyword}
 });
 [pscustomobject]@{Name=$n;Desc=[string]$_.InterfaceDescription;Mac=[string]$_.MacAddress;Media=[string]$_.MediaType;Status=[string]$_.Status;LinkSpeed=[string]$_.LinkSpeed;
  Magic=$(if($pm){[string]$pm.WakeOnMagicPacket}else{''});Pattern=$(if($pm){[string]$pm.WakeOnPattern}else{''});SleepOnDisc=$(if($pm){[string]$pm.DeviceSleepOnDisconnect}else{''});Adv=$adv}
});
$w=@(powercfg /devicequery wake_armed); $v=(powercfg /a | Out-String); $wt=(powercfg /waketimers | Out-String);
$b=Get-CimInstance Win32_BIOS -ErrorAction SilentlyContinue | Select-Object -First 1;
$mb=Get-CimInstance Win32_BaseBoard -ErrorAction SilentlyContinue | Select-Object -First 1;
$bi=[pscustomobject]@{Manufacturer=$(if($b){[string]$b.Manufacturer}else{''});Version=$(if($b){[string]$b.SMBIOSBIOSVersion}else{''});ReleaseDate=$(if($b -and $b.ReleaseDate){$b.ReleaseDate.ToString('yyyy-MM-dd')}else{''});Board=$(if($mb){($mb.Manufacturer+' '+$mb.Product).Trim()}else{''})};
$tk=@(Get-ScheduledTask -ErrorAction SilentlyContinue | Where-Object { $_.Settings.WakeToRun -eq $true } | ForEach-Object {
 $info=$_ | Get-ScheduledTaskInfo -ErrorAction SilentlyContinue;
 [pscustomobject]@{TaskName=[string]$_.TaskName;TaskPath=[string]$_.TaskPath;State=[string]$_.State;Author=[string]$_.Author;Description=[string]$_.Description;
  NextRun=$(if($info -and $info.NextRunTime){$info.NextRunTime.ToString('yyyy-MM-dd HH:mm:ss')}else{''});
  LastRun=$(if($info -and $info.LastRunTime -and $info.LastRunTime.Year -gt 1990){$info.LastRunTime.ToString('yyyy-MM-dd HH:mm:ss')}else{''});
  Action=(@($_.Actions | ForEach-Object { ($_.Execute+' '+$_.Arguments).Trim() }) -join '; ')}
});
[pscustomobject]@{Adapters=$a;Armed=$w;Avail=$v;WakeTimersOut=$wt;Bios=$bi;Tasks=$tk} | ConvertTo-Json -Compress -Depth 5`, 45*time.Second, &raw)

	armed := strings.ToLower(strings.Join(raw.Armed, "\n"))
	for _, ad := range raw.Adapters {
		hw := WolNicHw{
			Name:         ad.Name,
			Desc:         ad.Desc,
			MAC:          strings.ToLower(strings.ReplaceAll(ad.Mac, "-", ":")),
			Status:       ad.Status,
			LinkSpeed:    ad.LinkSpeed,
			Wired:        strings.Contains(ad.Media, "802.3"),
			AllowWake:    "off",
			MagicPacket:  ad.Magic,
			PatternMatch: ad.Pattern,
			SleepOnDisc:  ad.SleepOnDisc,
		}
		if strings.Contains(armed, strings.ToLower(ad.Desc)) && ad.Desc != "" {
			hw.AllowWake = "on"
		}
		for _, f := range ad.Adv {
			hw.Flags = append(hw.Flags, WolFlag{Name: f.DisplayName, Keyword: f.RegistryKeyword, Value: f.DisplayValue})
		}
		rep.Hardware = append(rep.Hardware, hw)
	}

	rep.Bios.Manufacturer = raw.Bios.Manufacturer
	rep.Bios.Version = raw.Bios.Version
	rep.Bios.ReleaseDate = raw.Bios.ReleaseDate
	rep.Bios.Board = raw.Bios.Board
	section := ""
	for _, line := range strings.Split(raw.Avail, "\n") {
		tr := strings.TrimSpace(line)
		low := strings.ToLower(tr)
		switch {
		case strings.Contains(low, "following sleep states are available"):
			section = "avail"
		case strings.Contains(low, "following sleep states are not available"):
			section = "unavail"
		case tr == "":
		case section == "avail" && !strings.HasPrefix(line, "\t") && !strings.HasPrefix(tr, "The "):
			rep.Bios.SleepStates = append(rep.Bios.SleepStates, tr)
		case section == "unavail" && !strings.HasPrefix(line, "\t") && !strings.HasPrefix(tr, "The ") && !strings.HasPrefix(tr, "An "):
			rep.Bios.Unavailable = append(rep.Bios.Unavailable, tr)
		}
	}

	for _, t := range raw.Tasks {
		rep.WakeSources = append(rep.WakeSources, WolWakeSource{
			ID:          "task:" + t.TaskPath + t.TaskName,
			Kind:        "task",
			Name:        t.TaskName,
			Path:        t.TaskPath,
			State:       t.State,
			CanWake:     true,
			CanDisable:  true,
			Author:      t.Author,
			Description: t.Description,
			Action:      t.Action,
			NextRun:     t.NextRun,
			LastRun:     t.LastRun,
		})
	}

	// Also parse active OS wake timers from `powercfg /waketimers`
	var cur *WolWakeSource
	for _, line := range strings.Split(raw.WakeTimersOut, "\n") {
		tr := strings.TrimSpace(line)
		if strings.HasPrefix(tr, "Timer set by ") {
			if cur != nil {
				rep.WakeSources = append(rep.WakeSources, *cur)
			}
			kind := "timer"
			if strings.Contains(tr, "[SERVICE]") {
				kind = "service"
			}
			cur = &WolWakeSource{
				ID:      "timer:" + tr,
				Kind:    kind,
				Name:    strings.TrimPrefix(tr, "Timer set by "),
				State:   "Active",
				CanWake: true,
			}
		} else if cur != nil && strings.HasPrefix(tr, "Reason:") {
			cur.Description = strings.TrimSpace(strings.TrimPrefix(tr, "Reason:"))
		}
	}
	if cur != nil {
		rep.WakeSources = append(rep.WakeSources, *cur)
	}

	return rep
}

func disableWakeSource(id, kind, mode string) error {
	if id == "global:waketimers" || kind == "global" {
		return applyWakeTimers(false)
	}
	if kind == "task" || strings.HasPrefix(id, "task:") {
		full := strings.TrimPrefix(id, "task:")
		idx := strings.LastIndex(full, `\`)
		if idx < 0 {
			return errors.New("invalid task path")
		}
		taskPath := full[:idx+1]
		taskName := full[idx+1:]
		if taskName == "" {
			return errors.New("missing task name")
		}
		script := `$t = Get-ScheduledTask -TaskPath $env:AT_TP -TaskName $env:AT_TN -ErrorAction Stop; $t.Settings.WakeToRun = $false; Set-ScheduledTask -InputObject $t | Out-Null`
		if mode == "disable" {
			script = `Disable-ScheduledTask -TaskPath $env:AT_TP -TaskName $env:AT_TN -ErrorAction Stop | Out-Null`
		}
		cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
		cmd.Env = append(os.Environ(), "AT_TP="+taskPath, "AT_TN="+taskName)
		out, err := cmd.CombinedOutput()
		if err != nil {
			msg := strings.TrimSpace(string(out))
			if msg != "" {
				return errors.New(msg)
			}
			return err
		}
		return nil
	}
	return errors.New("this wake source cannot be disabled individually; disable Wake Timers globally instead")
}

// ---------- tools ----------

func pingArgs(n int) []string { return []string{"-n", strconv.Itoa(n), "-w", "2000"} }

func traceCmd(host string) (string, []string) {
	return "tracert", []string{"-d", "-h", "20", "-w", "1000", host}
}

func eventLog(hours int, level, q string, limit int) ([]map[string]any, error) {
	lv := map[string]string{"critical": "1", "error": "1,2", "warning": "1,2,3"}[level]
	if lv == "" {
		lv = "1,2,3"
	}
	var raw any
	err := psJSON(fmt.Sprintf(`ConvertTo-Json -Compress @(Get-WinEvent -FilterHashtable @{LogName='System','Application';Level=%s;StartTime=(Get-Date).AddHours(-%d)} -MaxEvents %d -ErrorAction SilentlyContinue |
 ForEach-Object { [pscustomobject]@{time=[int64](($_.TimeCreated.ToUniversalTime())-[datetime]'1970-01-01').TotalSeconds;level=[string]$_.LevelDisplayName;source=$_.ProviderName;id=$_.Id;log=$_.LogName;message=[string]$_.Message} })`, lv, hours, limit*2), 60*time.Second, &raw)
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(raw)
	var l []map[string]any
	json.Unmarshal(b, &l)
	out := []map[string]any{}
	for _, e := range l {
		if q != "" && !strings.Contains(strings.ToLower(fmt.Sprint(e["message"], e["source"])), strings.ToLower(q)) {
			continue
		}
		if m, ok := e["message"].(string); ok && len(m) > 2000 {
			e["message"] = m[:2000]
		}
		out = append(out, e)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func updateStatus() map[string]any {
	var r struct {
		Titles []string
		Last   string
		Error  string
	}
	psJSON(`$t=@();$e='';try{$s=New-Object -ComObject Microsoft.Update.Session;$res=$s.CreateUpdateSearcher().Search("IsInstalled=0 and IsHidden=0 and Type='Software'");foreach($u in $res.Updates){$t+=$u.Title}}catch{$e=$_.Exception.Message};
 $h=Get-HotFix -ErrorAction SilentlyContinue | Where-Object InstalledOn | Sort-Object InstalledOn -Descending | Select-Object -First 1;
 [pscustomobject]@{Titles=$t;Last=$(if($h){$h.InstalledOn.ToString('yyyy-MM-dd')+' '+$h.HotFixID}else{''});Error=$e} | ConvertTo-Json -Compress`, 6*time.Minute, &r)
	out := map[string]any{"pending": len(r.Titles), "titles": r.Titles, "lastInstall": r.Last, "rebootRequired": systemInfo()["rebootPending"]}
	if r.Error != "" {
		out["error"] = r.Error
	}
	return out
}

var netstatRe = regexp.MustCompile(`^\s*(TCP|UDP)\s+(\S+)\s+(\S+)\s+(\S+)?\s*(\d+)\s*$`)

func connections() []map[string]any {
	o, err := runCmd(15*time.Second, "netstat", "-ano")
	if err != nil {
		return nil
	}
	names := map[int]string{}
	for _, p := range procList() {
		names[p.PID] = p.Name
	}
	out := []map[string]any{}
	for _, l := range strings.Split(o, "\n") {
		m := netstatRe.FindStringSubmatch(strings.TrimRight(l, "\r"))
		if m == nil {
			continue
		}
		pid, _ := strconv.Atoi(m[5])
		st := m[4]
		if m[1] == "UDP" {
			st = ""
		}
		out = append(out, map[string]any{"proto": strings.ToLower(m[1]), "local": m[2], "remote": m[3], "state": st, "pid": pid, "process": names[pid]})
	}
	return out
}

func adapterDetails() any {
	var raw any
	psJSON(`ConvertTo-Json -Compress -Depth 4 @(Get-NetAdapter -ErrorAction SilentlyContinue | ForEach-Object { $c = Get-NetIPConfiguration -InterfaceIndex $_.ifIndex -ErrorAction SilentlyContinue;
 $d = Get-NetIPInterface -InterfaceIndex $_.ifIndex -AddressFamily IPv4 -ErrorAction SilentlyContinue;
 [pscustomobject]@{name=$_.Name;desc=$_.InterfaceDescription;status=[string]$_.Status;speed=$_.LinkSpeed;mac=$_.MacAddress;media=[string]$_.MediaType;
 ipv4=@($c.IPv4Address | ForEach-Object { $_.IPAddress + '/' + $_.PrefixLength });ipv6=@($c.IPv6Address | ForEach-Object { $_.IPAddress });
 gateway=@($c.IPv4DefaultGateway | ForEach-Object { $_.NextHop });dns=@($c.DNSServer | Where-Object AddressFamily -eq 2 | ForEach-Object { $_.ServerAddresses });
 dhcp=$(if($d){[string]$d.Dhcp}else{''})} })`, 40*time.Second, &raw)
	if w, err := runCmd(10*time.Second, "netsh", "wlan", "show", "interfaces"); err == nil && raw != nil {
		wifi := map[string]string{}
		for _, l := range strings.Split(w, "\n") {
			if k, v, ok := strings.Cut(l, " : "); ok {
				wifi[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
		if wifi["SSID"] != "" {
			return map[string]any{"adapters": raw, "wifi": map[string]string{"ssid": wifi["SSID"], "signal": wifi["Signal"], "channel": wifi["Channel"], "band": wifi["Band"], "rate": wifi["Receive rate (Mbps)"]}}
		}
	}
	return map[string]any{"adapters": raw}
}

func adapterAction(name, action string) error {
	var err error
	var out string
	switch action {
	case "renew":
		out, err = runCmd(60*time.Second, "ipconfig", "/renew", name)
	case "flushdns":
		out, err = runCmd(20*time.Second, "ipconfig", "/flushdns")
	case "disable":
		out, err = ps("Disable-NetAdapter -Name "+psQuote(name)+" -Confirm:$false", 30*time.Second)
	case "enable":
		out, err = ps("Enable-NetAdapter -Name "+psQuote(name)+" -Confirm:$false", 30*time.Second)
	default:
		return errors.New("unknown action")
	}
	if err != nil {
		return fmt.Errorf("%v %s", err, strings.TrimSpace(out))
	}
	return nil
}

func smbShares() map[string]any {
	var raw any
	psJSON(`[pscustomobject]@{shares=@(Get-SmbShare -ErrorAction SilentlyContinue | Where-Object { -not $_.Special } | Select-Object Name,Path,Description,CurrentUsers);
 sessions=@(Get-SmbSession -ErrorAction SilentlyContinue | Select-Object ClientComputerName,ClientUserName,NumOpens,SecondsExists,Dialect);
 files=@(Get-SmbOpenFile -ErrorAction SilentlyContinue | Select-Object ClientComputerName,ClientUserName,Path)} | ConvertTo-Json -Compress -Depth 4`, 30*time.Second, &raw)
	if m, ok := raw.(map[string]any); ok {
		return m
	}
	return map[string]any{"shares": []any{}, "sessions": []any{}, "files": []any{}}
}

func runScript(shell, body string, env map[string]string, timeout time.Duration) (string, error) {
	ext, args := ".ps1", []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File"}
	name := filepath.Join(os.Getenv("SystemRoot"), `System32\WindowsPowerShell\v1.0\powershell.exe`)
	if shell == "cmd" {
		ext, args, name = ".cmd", []string{"/c"}, "cmd.exe"
	}
	f, err := os.CreateTemp("", "at-script-*"+ext)
	if err != nil {
		return "", err
	}
	if ext == ".ps1" {
		f.Write([]byte{0xEF, 0xBB, 0xBF})
		body = "[Console]::OutputEncoding=[Text.Encoding]::UTF8\r\n" + body
	}
	f.WriteString(strings.ReplaceAll(body, "\r\n", "\n"))
	f.Close()
	defer os.Remove(f.Name())
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c := exec.CommandContext(ctx, name, append(args, f.Name())...)
	hideWindow(c)
	c.Env = os.Environ()
	for k, v := range env {
		c.Env = append(c.Env, k+"="+v)
	}
	out, err := c.CombinedOutput()
	s := string(out)
	if ext == ".cmd" {
		s = decodeConsole(out)
	}
	if ctx.Err() != nil {
		return s, errors.New("the script ran too long and was stopped")
	}
	return s, err
}

// setWakeTimer creates a scheduled task that wakes the PC (wake timers work even where Wake-on-LAN does not).
func setWakeTimer(id string, at time.Time) error {
	if !validSafeID(id) {
		return errors.New("invalid schedule id")
	}
	xml := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo><Description>Action Tunnel schedule wake timer</Description></RegistrationInfo>
  <Triggers><TimeTrigger><StartBoundary>%s</StartBoundary><Enabled>true</Enabled></TimeTrigger></Triggers>
  <Principals><Principal id="Author"><UserId>S-1-5-18</UserId><RunLevel>HighestAvailable</RunLevel></Principal></Principals>
  <Settings><WakeToRun>true</WakeToRun><DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries><StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
  <ExecutionTimeLimit>PT5M</ExecutionTimeLimit><Enabled>true</Enabled><StartWhenAvailable>false</StartWhenAvailable></Settings>
  <Actions Context="Author"><Exec><Command>cmd.exe</Command><Arguments>/c exit 0</Arguments></Exec></Actions>
</Task>`, at.Format("2006-01-02T15:04:05"))
	f, err := os.CreateTemp("", "at-wake-*.xml")
	if err != nil {
		return err
	}
	u := utf16.Encode([]rune(xml))
	b := []byte{0xFF, 0xFE}
	for _, x := range u {
		b = append(b, byte(x), byte(x>>8))
	}
	f.Write(b)
	f.Close()
	defer os.Remove(f.Name())
	out, err := runCmd(30*time.Second, "schtasks", "/Create", "/F", "/TN", `ActionTunnel\Wake-`+id, "/XML", f.Name())
	if err != nil {
		return fmt.Errorf("%v %s", err, out)
	}
	return nil
}

func clearWakeTimer(id string) {
	if !validSafeID(id) {
		return
	}
	runCmd(20*time.Second, "schtasks", "/Delete", "/F", "/TN", `ActionTunnel\Wake-`+id)
}

var arpRe = regexp.MustCompile(`^\s*(\d+\.\d+\.\d+\.\d+)\s+([0-9a-fA-F]{2}(?:-[0-9a-fA-F]{2}){5})\s`)

func arpTable() map[string]string {
	out := map[string]string{}
	o, _ := runCmd(10*time.Second, "arp", "-a")
	for _, l := range strings.Split(o, "\n") {
		if m := arpRe.FindStringSubmatch(l); m != nil {
			mac := strings.ToLower(strings.ReplaceAll(m[2], "-", ":"))
			if mac != "ff:ff:ff:ff:ff:ff" && !strings.HasPrefix(mac, "01:00:5e") && !strings.HasPrefix(m[1], "224.") && !strings.HasPrefix(m[1], "239.") && !strings.HasSuffix(m[1], ".255") {
				out[m[1]] = mac
			}
		}
	}
	return out
}

var gwCache struct {
	sync.Mutex
	v  string
	at time.Time
}

func defaultGateway() string {
	gwCache.Lock()
	defer gwCache.Unlock()
	if time.Since(gwCache.at) < 5*time.Minute {
		return gwCache.v
	}
	o, _ := ps(`(Get-NetRoute -DestinationPrefix 0.0.0.0/0 -ErrorAction SilentlyContinue | Sort-Object RouteMetric | Select-Object -First 1).NextHop`, 20*time.Second)
	gwCache.v, gwCache.at = strings.TrimSpace(o), time.Now()
	return gwCache.v
}

func rootDirs() []string {
	out := []string{}
	mask, _, _ := pGetLogicalDrives.Call()
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		rp, _ := windows.UTF16PtrFromString(root)
		if t, _, _ := pGetDriveTypeW.Call(uintptr(unsafe.Pointer(rp))); t >= 2 && t <= 4 {
			out = append(out, root)
		}
	}
	return out
}

// secureDataDir limits the data folder to SYSTEM and Administrators. The vault key
// is protected with machine-scope DPAPI, so the folder's permissions are what keep
// ordinary users of this PC away from it (ProgramData is readable by Users by default).
func secureDataDir(dir string) {
	// Owner SYSTEM, protected DACL: full control for SYSTEM and Administrators only.
	// Setting the owner as well matters: a standard user may have created the folder first.
	sd, err := windows.SecurityDescriptorFromString("O:SYD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if err != nil {
		log.Fatalf("cannot build the data folder permissions: %v", err)
	}
	owner, _, _ := sd.Owner()
	dacl, _, _ := sd.DACL()
	enablePrivilege("SeTakeOwnershipPrivilege")
	enablePrivilege("SeRestorePrivilege")
	if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		owner, nil, dacl, nil); err != nil {
		log.Fatalf("cannot secure the data folder %s (run as administrator): %v", dir, err)
	}
	// existing files take the folder's permissions
	runCmd(60*time.Second, "icacls", filepath.Join(dir, "*"), "/reset", "/T", "/C", "/Q")
}

// helperSession finds which Windows session the local caller runs in, from the
// owner of its TCP connection. The caller's own claim is never trusted.
func helperSession(r *http.Request) (int, error) {
	host, ps, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || host != "127.0.0.1" {
		return 0, errors.New("not a local IPv4 connection")
	}
	cport, _ := strconv.Atoi(ps)
	_, sps, _ := net.SplitHostPort(r.Host)
	sport, _ := strconv.Atoi(sps)
	var size uint32
	pGetExtendedTcpTable.Call(0, uintptr(unsafe.Pointer(&size)), 0, 2, 4, 0)
	if size == 0 {
		return 0, errors.New("no TCP table")
	}
	buf := make([]byte, size+1024)
	size = uint32(len(buf))
	if rc, _, _ := pGetExtendedTcpTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, 2, 4, 0); rc != 0 {
		return 0, errors.New("TCP table unavailable")
	}
	if len(buf) < 4 {
		return 0, errors.New("TCP table too small")
	}
	n := binary.LittleEndian.Uint32(buf[0:4])
	ntohs := func(v uint32) int { return int(v&0xff)<<8 | int(v>>8&0xff) }
	for i := uint32(0); i < n; i++ {
		off := 4 + uint64(i)*24
		if off+24 > uint64(len(buf)) {
			break
		}
		row := buf[off:]
		lport := ntohs(binary.LittleEndian.Uint32(row[8:]))
		rport := ntohs(binary.LittleEndian.Uint32(row[16:]))
		if lport == cport && (sport == 0 || rport == sport) {
			pid := binary.LittleEndian.Uint32(row[20:])
			var s uint32
			if err := windows.ProcessIdToSessionId(pid, &s); err != nil {
				return 0, err
			}
			return int(s), nil
		}
	}
	return 0, errors.New("caller not found")
}

func activeSession() int {
	s := windows.WTSGetActiveConsoleSessionId()
	if s == 0xFFFFFFFF {
		return 0
	}
	return int(s)
}

// publishFingerprint writes the certificate fingerprint where only administrators can
// write and every user can read, so the tray app can pin it.
func publishFingerprint(fp string) {
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, `SOFTWARE\ActionTunnel`, registry.SET_VALUE)
	if err != nil {
		return
	}
	k.SetStringValue("CertFP", fp)
	k.Close()
}

// attachConsole: the program is built without a console (it is headless); when it is
// started from a command prompt (Install.cmd), print there.
func attachConsole() {
	k := windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")
	if r, _, _ := k.Call(uintptr(0xFFFFFFFF)); r == 0 { // ATTACH_PARENT_PROCESS
		return
	}
	if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout, os.Stderr = f, f
		log.SetOutput(f)
	}
}

// setClipboard puts text on the clipboard of the signed-in desktop.
func setClipboard(text string) bool {
	u32 := windows.NewLazySystemDLL("user32.dll")
	open, empty, set, closeC := u32.NewProc("OpenClipboard"), u32.NewProc("EmptyClipboard"), u32.NewProc("SetClipboardData"), u32.NewProc("CloseClipboard")
	galloc, glock, gunlock := kernel32.NewProc("GlobalAlloc"), kernel32.NewProc("GlobalLock"), kernel32.NewProc("GlobalUnlock")
	if r, _, _ := open.Call(0); r == 0 {
		return false
	}
	defer closeC.Call()
	empty.Call()
	// Windows programs want CR LF line ends
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	w := utf16.Encode([]rune(text + "\x00"))
	h, _, _ := galloc.Call(0x0002, uintptr(len(w)*2)) // GMEM_MOVEABLE
	if h == 0 {
		return false
	}
	p, _, _ := glock.Call(h)
	kernel32.NewProc("RtlMoveMemory").Call(p, uintptr(unsafe.Pointer(&w[0])), uintptr(len(w)*2))
	gunlock.Call(h)
	r, _, _ := set.Call(13, h) // CF_UNICODETEXT
	return r != 0
}

// watchClipboard calls got with each new text copied on the signed-in desktop, until stop closes.
func watchClipboard(stop <-chan struct{}, got func(string)) {
	number := windows.NewLazySystemDLL("user32.dll").NewProc("GetClipboardSequenceNumber")
	last, _, _ := number.Call()
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
		n, _, _ := number.Call()
		if n == last {
			continue
		}
		if text, ok := getClipboard(); ok {
			last = n
			got(text)
		}
	}
}

// getClipboard reads the clipboard's text ("" when it holds none); false while another
// program has it open.
func getClipboard() (string, bool) {
	runtime.LockOSThread() // the clipboard is opened and closed by one thread
	defer runtime.UnlockOSThread()
	u32 := windows.NewLazySystemDLL("user32.dll")
	if r, _, _ := u32.NewProc("OpenClipboard").Call(0); r == 0 {
		return "", false
	}
	defer u32.NewProc("CloseClipboard").Call()
	h, _, _ := u32.NewProc("GetClipboardData").Call(13) // CF_UNICODETEXT
	if h == 0 {
		return "", true
	}
	p, _, _ := kernel32.NewProc("GlobalLock").Call(h)
	if p == 0 {
		return "", true
	}
	defer kernel32.NewProc("GlobalUnlock").Call(h)
	n, _, _ := kernel32.NewProc("GlobalSize").Call(h)
	if n > vncClipMax*2 {
		return "", true
	}
	buf := make([]uint16, n/2)
	if len(buf) > 0 {
		kernel32.NewProc("RtlMoveMemory").Call(uintptr(unsafe.Pointer(&buf[0])), p, uintptr(len(buf)*2))
	}
	return windows.UTF16ToString(buf), true
}

func showMessage(title, text string) {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	windows.MessageBox(0, m, t, 0x40)
}

// pawnIOState: "ok" when the PawnIO driver service is registered, "missing" otherwise.
func pawnIOState() string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\PawnIO`, registry.QUERY_VALUE)
	if err != nil {
		return "missing"
	}
	k.Close()
	return "ok"
}

var netProfile struct {
	sync.Mutex
	at      time.Time
	msg     string
	running bool
}

// netProfileWarning reports networks Windows treats as Public. Action Tunnel's
// firewall rules allow private and domain networks only, so on a Public network the
// PC can still call out (it looks online now and then) but nothing can reach it.
// It answers from a cache at once (callers may hold a.mu) and refreshes in the background.
func netProfileWarning() string {
	netProfile.Lock()
	defer netProfile.Unlock()
	if time.Since(netProfile.at) > time.Minute && !netProfile.running {
		netProfile.running = true
		go func() {
			c := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
				"Get-NetConnectionProfile | Where-Object NetworkCategory -eq 'Public' | ForEach-Object { $_.InterfaceAlias + ' (' + $_.Name + ')' }")
			hideWindow(c)
			out, err := c.Output()
			msg := ""
			if err == nil {
				if s := strings.TrimSpace(decodeConsole(out)); s != "" {
					msg = "Windows treats this network as Public: " + strings.Join(strings.Fields(strings.ReplaceAll(s, "\r\n", "; ")), " ") +
						". Action Tunnel accepts connections on Private and domain networks only, so other Cluster Nodes cannot reach this PC. In Windows, open Settings > Network & internet > the network, and choose Private."
				}
			}
			netProfile.Lock()
			netProfile.msg, netProfile.at, netProfile.running = msg, time.Now(), false
			netProfile.Unlock()
		}()
	}
	return netProfile.msg
}

// osRoutes (0.9.10): the IPv4 routes through a gateway (routes.go keeps the static ones to
// other home networks). Called in the background, at most every 5 minutes.
func osRoutes() []RouteInfo {
	var rows []struct {
		DestinationPrefix, NextHop, InterfaceAlias string
		RouteMetric                                int
	}
	var one struct {
		DestinationPrefix, NextHop, InterfaceAlias string
		RouteMetric                                int
	}
	script := `@(Get-NetRoute -AddressFamily IPv4 -ErrorAction SilentlyContinue | Where-Object { $_.NextHop -ne '0.0.0.0' -and $_.DestinationPrefix -ne '0.0.0.0/0' } | Select-Object DestinationPrefix,NextHop,InterfaceAlias,RouteMetric) | ConvertTo-Json -Compress`
	out, err := ps(script, 20*time.Second)
	if err != nil && out == "" {
		return nil
	}
	if strings.HasPrefix(out, "{") { // one route: PowerShell drops the array
		if json.Unmarshal([]byte(out), &one) == nil {
			rows = append(rows, one)
		}
	} else {
		json.Unmarshal([]byte(out), &rows)
	}
	res := []RouteInfo{}
	for _, r := range rows {
		res = append(res, RouteInfo{Dest: r.DestinationPrefix, Via: r.NextHop, Iface: r.InterfaceAlias, Metric: r.RouteMetric})
	}
	return res
}
