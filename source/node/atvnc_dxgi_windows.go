//go:build windows

package main

// Action Tunnel VNC on Windows: DXGI Desktop Duplication (IDXGIOutput1), as the remote screen
// uses (windows/ActionTunnel.Desktop/Dxgi.cs). The graphics card hands over each monitor's
// composed picture and says when nothing changed, where GDI reads the whole desktop back every
// time (about 44 ms on three monitors). The COM calls go through the interfaces' function
// tables by slot number. Anything that fails leaves GDI to do the work.

import (
	"errors"
	"fmt"
	"image"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type comObj struct{ vtbl *[64]uintptr }

func (o *comObj) call(slot int, args ...uintptr) uint32 {
	r, _, _ := syscall.SyscallN(o.vtbl[slot], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return uint32(r)
}

func (o *comObj) release() {
	if o != nil {
		o.call(2)
	}
}

func (o *comObj) query(iid *windows.GUID) (*comObj, error) {
	var out *comObj
	if hr := o.call(0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out))); int32(hr) < 0 {
		return nil, fmt.Errorf("QueryInterface 0x%08X", hr)
	}
	return out, nil
}

var (
	pCreateDXGIFactory1 = windows.NewLazySystemDLL("dxgi.dll").NewProc("CreateDXGIFactory1")
	pD3D11CreateDevice  = windows.NewLazySystemDLL("d3d11.dll").NewProc("D3D11CreateDevice")

	iidDXGIFactory1   = windows.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba, Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	iidDXGIOutput1    = windows.GUID{Data1: 0x00cddea8, Data2: 0x939b, Data3: 0x4b83, Data4: [8]byte{0xa3, 0x40, 0xa6, 0x85, 0x22, 0x66, 0x66, 0xcc}}
	iidD3D11Texture2D = windows.GUID{Data1: 0x6f15aaf2, Data2: 0xd208, Data3: 0x4e89, Data4: [8]byte{0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}}
)

const dxgiWaitTimeout = 0x887A0027

type d3dTextureDesc struct {
	width, height, mips, array, format, samples, quality, usage, bind, cpu, misc uint32
}

type dxgiOutput struct {
	at                    image.Rectangle // in virtual screen coordinates
	device, context, dupl *comObj
	staging               *comObj
}

type vncDXGI struct {
	outs []*dxgiOutput
	only image.Rectangle // empty: every monitor
}

func (d *vncDXGI) close() {
	if d == nil {
		return
	}
	for _, o := range d.outs {
		o.staging.release()
		o.dupl.release()
		o.context.release()
		o.device.release()
	}
	d.outs = nil
}

// openVNCDXGI duplicates every monitor of the desktop (or, with only, just that one), or
// fails: a picture with a monitor missing is worse than a slow one.
func openVNCDXGI(only image.Rectangle) (*vncDXGI, error) {
	if err := pCreateDXGIFactory1.Find(); err != nil {
		return nil, err
	}
	var factory *comObj
	if hr, _, _ := pCreateDXGIFactory1.Call(uintptr(unsafe.Pointer(&iidDXGIFactory1)), uintptr(unsafe.Pointer(&factory))); int32(hr) < 0 {
		return nil, fmt.Errorf("DXGI factory 0x%08X", uint32(hr))
	}
	defer factory.release()
	d := &vncDXGI{only: only}
	for a := 0; ; a++ {
		var adapter *comObj
		if int32(factory.call(12, uintptr(a), uintptr(unsafe.Pointer(&adapter)))) < 0 { // EnumAdapters1
			break
		}
		err := d.addAdapter(adapter)
		adapter.release()
		if err != nil {
			d.close()
			return nil, err
		}
	}
	monitors, _, _ := pGetMetrics.Call(80) // SM_CMONITORS
	if !only.Empty() {
		monitors = 1
	}
	if len(d.outs) == 0 || len(d.outs) != int(monitors) {
		n := len(d.outs)
		d.close()
		return nil, fmt.Errorf("graphics outputs for %d of %d monitors", n, monitors)
	}
	return d, nil
}

func (d *vncDXGI) addAdapter(adapter *comObj) error {
	for i := 0; ; i++ {
		var output *comObj
		if int32(adapter.call(7, uintptr(i), uintptr(unsafe.Pointer(&output)))) < 0 { // EnumOutputs
			return nil
		}
		err := d.addOutput(adapter, output)
		output.release()
		if err != nil {
			return err
		}
	}
}

func (d *vncDXGI) addOutput(adapter, output *comObj) error {
	var desc struct {
		name                     [32]uint16
		left, top, right, bottom int32
		attached, rotation       int32
		monitor                  uintptr
	}
	if int32(output.call(7, uintptr(unsafe.Pointer(&desc)))) < 0 || desc.attached == 0 { // GetDesc
		return nil
	}
	at := image.Rect(int(desc.left), int(desc.top), int(desc.right), int(desc.bottom))
	if !d.only.Empty() && at != d.only {
		return nil
	}
	if desc.rotation > 1 {
		return errors.New("a screen is rotated")
	}
	o := &dxgiOutput{at: at}
	d.outs = append(d.outs, o) // closed with the rest if what follows fails
	// D3D_DRIVER_TYPE_UNKNOWN with this adapter; BGRA support; SDK 7
	if hr, _, _ := pD3D11CreateDevice.Call(uintptr(unsafe.Pointer(adapter)), 0, 0, 0x20, 0, 0, 7,
		uintptr(unsafe.Pointer(&o.device)), 0, uintptr(unsafe.Pointer(&o.context))); int32(hr) < 0 {
		return fmt.Errorf("Direct3D device 0x%08X", uint32(hr))
	}
	out1, err := output.query(&iidDXGIOutput1)
	if err != nil {
		return err
	}
	defer out1.release()
	if hr := out1.call(22, uintptr(unsafe.Pointer(o.device)), uintptr(unsafe.Pointer(&o.dupl))); int32(hr) < 0 { // DuplicateOutput
		return fmt.Errorf("DuplicateOutput 0x%08X", hr)
	}
	return nil
}

// update writes the monitors that changed into pic (the virtual screen at r, 4 bytes a
// pixel) and says whether any did.
func (d *vncDXGI) update(pic []byte, r image.Rectangle) (bool, error) {
	changed := false
	for _, o := range d.outs {
		c, err := o.update(pic, r)
		if err != nil {
			return false, err
		}
		changed = changed || c
	}
	return changed, nil
}

func (o *dxgiOutput) update(pic []byte, r image.Rectangle) (bool, error) {
	var info struct {
		lastPresent, lastMouse     int64
		accumulated, coalesced     uint32
		masked, x, y, visible      int32
		metadataSize, pointerShape uint32
	}
	var res *comObj
	hr := o.dupl.call(8, 0, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&res))) // AcquireNextFrame
	if hr == dxgiWaitTimeout {
		return false, nil
	}
	if int32(hr) < 0 {
		return false, fmt.Errorf("AcquireNextFrame 0x%08X", hr)
	}
	defer o.dupl.call(14) // ReleaseFrame
	defer res.release()
	if info.lastPresent == 0 { // only the pointer moved
		return false, nil
	}
	tex, err := res.query(&iidD3D11Texture2D)
	if err != nil {
		return false, err
	}
	defer tex.release()
	var td d3dTextureDesc
	tex.call(10, uintptr(unsafe.Pointer(&td))) // GetDesc
	w, h := o.at.Dx(), o.at.Dy()
	if td.format != 87 || int(td.width) != w || int(td.height) != h { // B8G8R8A8_UNORM
		return false, fmt.Errorf("unexpected frame %dx%d format %d", td.width, td.height, td.format)
	}
	if !o.at.In(r) {
		return false, errors.New("the monitors have moved")
	}
	if o.staging == nil {
		td.mips, td.array, td.samples, td.quality = 1, 1, 1, 0
		td.usage, td.bind, td.cpu, td.misc = 3, 0, 0x20000, 0                                                            // staging, CPU read
		if hr := o.device.call(5, uintptr(unsafe.Pointer(&td)), 0, uintptr(unsafe.Pointer(&o.staging))); int32(hr) < 0 { // CreateTexture2D
			return false, fmt.Errorf("CreateTexture2D 0x%08X", hr)
		}
	}
	o.context.call(47, uintptr(unsafe.Pointer(o.staging)), uintptr(unsafe.Pointer(tex))) // CopyResource
	var m struct {
		data         *byte
		pitch, depth uint32
	}
	if hr := o.context.call(14, uintptr(unsafe.Pointer(o.staging)), 0, 1, 0, uintptr(unsafe.Pointer(&m))); int32(hr) < 0 { // Map, read
		return false, fmt.Errorf("Map 0x%08X", hr)
	}
	defer o.context.call(15, uintptr(unsafe.Pointer(o.staging)), 0) // Unmap
	if m.data == nil || int(m.pitch) < w*4 {
		return false, errors.New("invalid surface")
	}
	src := unsafe.Slice(m.data, int(m.pitch)*(h-1)+w*4)
	x, y := o.at.Min.X-r.Min.X, o.at.Min.Y-r.Min.Y
	for row := range h {
		at := ((y+row)*r.Dx() + x) * 4
		copy(pic[at:at+w*4], src[row*int(m.pitch):])
	}
	return true, nil
}
