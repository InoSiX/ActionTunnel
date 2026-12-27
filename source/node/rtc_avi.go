package main

// ffmpeg's encoded H.264 is read through its AVI muxer: every frame is one chunk with its
// length in front, so each goes on the moment it is encoded (a bare H.264 stream only shows
// where a frame ended when the next one starts).

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
)

const aviMaxChunk = 16 << 20

// aviVideo calls frame for every video chunk of an AVI stream written to a pipe.
func aviVideo(r io.Reader, frame func([]byte)) error {
	br := bufio.NewReaderSize(r, 256<<10)
	var h [8]byte
	for {
		if _, err := io.ReadFull(br, h[:]); err != nil {
			return err
		}
		id := string(h[:4])
		n := int(binary.LittleEndian.Uint32(h[4:]))
		if id == "RIFF" || id == "LIST" { // go inside: skip only the list's own type
			if _, err := br.Discard(4); err != nil {
				return err
			}
			continue
		}
		if n < 0 || n > aviMaxChunk {
			return errors.New("the encoder's output was not understood")
		}
		if id == "00dc" && n > 0 {
			b := make([]byte, n)
			if _, err := io.ReadFull(br, b); err != nil {
				return err
			}
			frame(b)
		} else if _, err := br.Discard(n); err != nil {
			return err
		}
		if n&1 == 1 { // chunks are padded to an even length
			if _, err := br.Discard(1); err != nil {
				return err
			}
		}
	}
}

// h264Repeater puts the stream's parameter sets (SPS, PPS) in front of every key frame that
// comes without them, so a viewer can start at any key frame (the Pi 4's encoder may say
// them only once).
type h264Repeater struct{ sps, pps []byte }

func (p *h264Repeater) frame(b []byte) []byte {
	var sps, pps, idr bool
	for i := 0; ; {
		j := bytes.Index(b[i:], []byte{0, 0, 1})
		if j < 0 || i+j+3 >= len(b) {
			break
		}
		at := i + j + 3
		end := len(b)
		if k := bytes.Index(b[at:], []byte{0, 0, 1}); k >= 0 {
			end = at + k
		}
		nal := bytes.TrimRight(b[at:end], "\x00")
		if len(nal) > 0 {
			switch nal[0] & 0x1f {
			case 7:
				sps, p.sps = true, append([]byte{0, 0, 0, 1}, nal...)
			case 8:
				pps, p.pps = true, append([]byte{0, 0, 0, 1}, nal...)
			case 5:
				idr = true
			}
		}
		i = at
	}
	if idr && (!sps || !pps) && p.sps != nil && p.pps != nil {
		out := append(append([]byte{}, p.sps...), p.pps...)
		return append(out, b...)
	}
	return b
}
