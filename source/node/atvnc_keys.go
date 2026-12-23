package main

// Action Tunnel VNC on Windows: X keysyms (what VNC viewers send) to Windows keys, and the
// comparing of two pictures of the screen. Kept apart so they are tested on every system.

import (
	"bytes"
	"image"
)

type vncKeyDown struct {
	vk, scan uint16
	flags    uint32 // KEYEVENTF_*
}

// keysym -> virtual key; extended keys (arrows, the Insert block, right Ctrl/Alt) say so.
var vncVKs = map[uint32]struct {
	vk  uint16
	ext bool
}{
	0xff08: {0x08, false}, 0xff09: {0x09, false}, 0xfe20: {0x09, false}, 0xff0d: {0x0d, false}, 0xff1b: {0x1b, false},
	0xffff: {0x2e, true}, 0xff63: {0x2d, true}, 0xff50: {0x24, true}, 0xff57: {0x23, true}, 0xff55: {0x21, true}, 0xff56: {0x22, true},
	0xff51: {0x25, true}, 0xff52: {0x26, true}, 0xff53: {0x27, true}, 0xff54: {0x28, true},
	0xffe1: {0xa0, false}, 0xffe2: {0xa1, false}, 0xffe3: {0xa2, false}, 0xffe4: {0xa3, true},
	0xffe9: {0xa4, false}, 0xffea: {0xa5, true}, 0xfe03: {0xa5, true}, 0xffeb: {0x5b, true}, 0xffec: {0x5c, true},
	0xffe7: {0x5b, true}, 0xffe8: {0x5c, true}, 0xff67: {0x5d, true}, 0xffe5: {0x14, false}, 0xff7f: {0x90, true},
	0xff14: {0x91, false}, 0xff13: {0x13, false}, 0xff61: {0x2c, true}, 0xff8d: {0x0d, true},
}

func vncVirtualKey(keysym uint32) (vncKeyDown, bool) {
	if keysym >= 0xffbe && keysym <= 0xffd5 { // F1..F24
		return vncKeyDown{vk: uint16(0x70 + keysym - 0xffbe)}, true
	}
	k, ok := vncVKs[keysym]
	if !ok {
		return vncKeyDown{}, false
	}
	d := vncKeyDown{vk: k.vk}
	if k.ext {
		d.flags = 1 // KEYEVENTF_EXTENDEDKEY
	}
	return d, true
}

// vncKeysymRune: the character a keysym types (Latin-1 and Unicode keysyms), or 0.
func vncKeysymRune(keysym uint32) rune {
	switch {
	case keysym >= 0x20 && keysym <= 0x7e, keysym >= 0xa0 && keysym <= 0xff:
		return rune(keysym)
	case keysym&0xff000000 == 0x01000000:
		return rune(keysym & 0x00ffffff)
	}
	return 0
}

// vncDiff brings prev up to date with cur (4 bytes a pixel) and says which parts changed,
// a tile's height at a time.
func vncDiff(prev, cur []byte, w, h int) []image.Rectangle {
	var out []image.Rectangle
	changed := make([]bool, (w+vncTile-1)/vncTile)
	for y0 := 0; y0 < h; y0 += vncTile {
		y1 := min(y0+vncTile, h)
		clear(changed)
		for y := y0; y < y1; y++ {
			row := y * w * 4
			if bytes.Equal(prev[row:row+w*4], cur[row:row+w*4]) {
				continue
			}
			for i := range changed {
				a, b := row+i*vncTile*4, row+min((i+1)*vncTile, w)*4
				if !bytes.Equal(prev[a:b], cur[a:b]) {
					changed[i] = true
					copy(prev[a:b], cur[a:b])
				}
			}
		}
		for i := 0; i < len(changed); i++ {
			if !changed[i] {
				continue
			}
			j := i
			for j < len(changed) && changed[j] {
				j++
			}
			out = append(out, image.Rect(i*vncTile, y0, min(j*vncTile, w), y1))
			i = j
		}
	}
	return out
}
