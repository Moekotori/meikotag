package dsd

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
)

const (
	sectorSize = 2048
	frameBits  = 2822400 / 75
	frameBytes = frameBits / 8
)

var errArea = errors.New("SACD 音频区或音频包不完整")

type packet struct {
	start, size int
	clock       int64 // -1 for a continuation
	pieces      int
}
type packets struct {
	list  [7]packet
	count int
	dst   bool
}

// A sector contains up to seven independent packets. Frame timestamps
// apply only to audio packet starts, never to padding or supplementary data.
func parseSector(b []byte, ch int) (packets, error) {
	var p packets
	if len(b) != sectorSize {
		return p, errArea
	}
	p.dst = b[0]&1 != 0
	np, nf := int(b[0]>>5), int((b[0]>>2)&7)
	width := 3
	if p.dst {
		width = 4
	}
	timeAt := 1 + np*2
	at := timeAt + nf*width
	for i := range np {
		h := binary.BigEndian.Uint16(b[1+2*i:])
		n := int(h & 0x7ff)
		if n > sectorSize-at {
			return p, errArea
		}
		switch h >> 11 & 7 {
		case 2:
			if n == 0 {
				return p, errArea
			}
			info := packet{start: at, size: n, clock: -1}
			if h&0x8000 != 0 {
				if nf == 0 {
					return p, errArea
				}
				t := b[timeAt : timeAt+width]
				if t[1] >= 60 || t[2] >= 75 {
					return p, errArea
				}
				info.clock = (int64(t[0])*60+int64(t[1]))*75 + int64(t[2])
				if p.dst {
					info.pieces = int(t[3] >> 2 & 31)
					if info.pieces == 0 || [...]int{2, 5, 6, 2}[t[3]&3] != ch {
						return p, errArea
					}
				}
				timeAt += width
				nf--
			}
			p.list[p.count] = info
			p.count++
		case 3, 7:
		default:
			return p, errArea
		}
		at += n
	}
	if nf != 0 {
		return p, errArea
	}
	return p, nil
}

// Disc is a seekable view over one SACD audio area. A small sector window
// serves sequential requests. A distant seek locates the frame by timecode
// without indexing the disc, allocating a track list or extracting files.
type Disc struct {
	ctx                             context.Context
	file                            *os.File
	offset, sectors, frames, origin int64
	ch                              int
	dst                             bool
	window                          [sectorSize * 32]byte
	first, end                      int64
	lastIndex, lastSector           int64
	lastDST                         bool
	data                            []byte
}

func OpenArea(ctx context.Context, path string, s Stream, dst bool) (*Disc, error) {
	if s.Offset < 0 || s.Offset%sectorSize != 0 || s.Size < sectorSize || s.Size%sectorSize != 0 || s.Samples < frameBits || s.Samples%frameBits != 0 || s.Rate != 2822400 || s.Channels != 2 && s.Channels != 5 && s.Channels != 6 {
		return nil, errArea
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	fi, e := f.Stat()
	if e != nil || !fi.Mode().IsRegular() || s.Offset > fi.Size()-s.Size {
		f.Close()
		return nil, errArea
	}
	d := &Disc{ctx: ctx, file: f, offset: s.Offset, sectors: s.Size / sectorSize, frames: s.Samples / frameBits, ch: s.Channels, dst: dst, lastIndex: -1}
	_, _, first, e := d.find(0, -1)
	if e != nil {
		d.Close()
		return nil, e
	}
	d.origin = first
	if _, _, e = d.Frame(0); e != nil {
		d.Close()
		return nil, e
	}
	return d, nil
}
func (d *Disc) Close() error  { return d.file.Close() }
func (d *Disc) Frames() int64 { return d.frames }
func (d *Disc) Channels() int { return d.ch }
func (d *Disc) sector(index int64) ([]byte, packets, error) {
	if e := d.ctx.Err(); e != nil {
		return nil, packets{}, e
	}
	if index < 0 || index >= d.sectors {
		return nil, packets{}, io.ErrUnexpectedEOF
	}
	if index < d.first || index >= d.end {
		n := min(d.sectors-index, int64(len(d.window)/sectorSize))
		if _, e := d.file.ReadAt(d.window[:n*sectorSize], d.offset+index*sectorSize); e != nil {
			return nil, packets{}, e
		}
		d.first, d.end = index, index+n
	}
	off := (index - d.first) * sectorSize
	b := d.window[off : off+sectorSize]
	p, e := parseSector(b, d.ch)
	if e == nil && p.dst && !d.dst {
		e = errArea
	}
	return b, p, e
}

// Find the first timestamp at or after an LSN. If the sector holds
// several short frames, prefer an exact match to the desired clock.
func (d *Disc) find(from, target int64) (int64, int, int64, error) {
	for sector := from; sector < min(from+64, d.sectors); sector++ {
		_, p, e := d.sector(sector)
		if e != nil {
			return 0, 0, 0, e
		}
		first := -1
		for i, info := range p.list[:p.count] {
			if info.clock < 0 {
				continue
			}
			if info.clock == target {
				return sector, i, target, nil
			}
			if first < 0 {
				first = i
			}
		}
		if first >= 0 {
			return sector, first, p.list[first].clock, nil
		}
	}
	return 0, 0, 0, io.EOF
}
func (d *Disc) locate(index int64) (int64, int, error) {
	target := d.origin + index
	low, high := int64(0), d.sectors
	at := index * d.sectors / d.frames
	if index == d.lastIndex+1 {
		sector, i, t, e := d.find(d.lastSector, target)
		if e != nil {
			return 0, 0, e
		}
		if t == target {
			return sector, i, nil
		}
		if t < target {
			sector, i, t, e = d.find(sector+1, target)
			if e != nil {
				return 0, 0, e
			}
			if t == target {
				return sector, i, nil
			}
		}
		return 0, 0, errArea
	}
	for low < high {
		sector, i, t, e := d.find(at, target)
		switch {
		case e == io.EOF:
			high = at
		case e != nil:
			return 0, 0, e
		case t == target:
			return sector, i, nil
		case t > target:
			high = at
		default:
			low = sector + 1
		}
		at = low + (high-low)/2
	}
	return 0, 0, errArea
}

// Frame returns borrowed bytes, valid until the next call. A DST area
// may include plain DSD sectors. Report the coding for each frame.
func (d *Disc) Frame(index int64) ([]byte, bool, error) {
	if index < 0 || index >= d.frames {
		return nil, false, io.EOF
	}
	if index == d.lastIndex {
		return d.data, d.lastDST, nil
	}
	start, i, e := d.locate(index)
	if e != nil {
		return nil, false, e
	}
	d.lastIndex = -1
	d.data = d.data[:0]
	raw := frameBytes * d.ch
	left := -1
	var dst bool
	for sector := start; sector < start+64; sector++ {
		b, p, e := d.sector(sector)
		if e != nil {
			return nil, false, e
		}
		for ; i < p.count; i++ {
			item := p.list[i]
			if len(d.data) == 0 {
				dst, left = p.dst, item.pieces
			} else if item.clock >= 0 || p.dst != dst {
				return nil, false, errArea
			}
			if len(d.data)+item.size > 64<<10 || !dst && len(d.data)+item.size > raw {
				return nil, false, errArea
			}
			d.data = append(d.data, b[item.start:item.start+item.size]...)
			left--
			if dst && left == 0 || !dst && len(d.data) == raw {
				d.lastIndex, d.lastSector, d.lastDST = index, start, dst
				return d.data, dst, nil
			}
		}
		i = 0
	}
	return nil, false, errArea
}

func OpenDisc(ctx context.Context, path string, s Stream, dst bool) (*Decoder, error) {
	area, e := OpenArea(ctx, path, s, dst)
	if e != nil {
		return nil, e
	}
	return openFramed(ctx, s, area)
}
