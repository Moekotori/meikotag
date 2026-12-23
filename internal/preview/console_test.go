package preview

import (
	"bytes"
	"encoding/binary"
	"errors"
	"slices"
	"testing"
)

func TestConsoleBlocks(t *testing.T) {
	le := binary.LittleEndian
	block := func(typ string, off, n uint32, b ...byte) []byte {
		h := le.AppendUint32([]byte(typ), off)
		return append(le.AppendUint32(h, n), b...)
	}
	p := &consoleProgram{}
	l := consoleLoader{ctx: t.Context(), p: p, base: -1, ver: snsfVersion, left: 64 << 20}
	for _, b := range [][]byte{block("", 2, 4, 1, 2, 3, 4), block("", 1, 1, 5)} {
		if e := l.sections(bytes.NewReader(b)); e != nil {
			t.Fatal(e)
		}
	}
	if !slices.Equal(p.code, []byte{0, 0, 1, 5, 3, 4}) {
		t.Fatal(p.code)
	}
	ram := append(block("", 0, 6, 2, 0, 0, 0, 4, 3), block("", 0xffffffff, 0)...)
	if e := l.sram(bytes.NewReader(ram), int64(len(ram))); e != nil || !slices.Equal(p.samples, []byte{255, 255, 4, 3}) {
		t.Fatal(p.samples, e)
	}
	for _, b := range [][]byte{ram[:12], block("", 0, 3, 1, 2, 3), block("", 0, 5, 0xff, 0xff, 0xff, 0xff, 0)} {
		if e := l.sram(bytes.NewReader(b), int64(len(b))); !errors.Is(e, errRender) {
			t.Fatal("bad SRAM accepted", b)
		}
	}
	for _, b := range [][]byte{block("", 8<<20, 1, 1), block("", 0xffffffff, 2, 1, 2), block("", 0, 2, 1), block("", 0, 1, 1, 2)} {
		if e := l.sections(bytes.NewReader(b)); !errors.Is(e, errRender) {
			t.Fatal("bad SNSF accepted", b)
		}
	}
	l.ver = qsfVersion
	for _, b := range [][]byte{block("Z80", 1<<20, 1, 3), block("SMP", 0, 0xffffffff), block("SMP", 2, 3, 3), block("KEY", 0, 12), block("XXX", 0, 1, 0)} {
		if e := l.sections(bytes.NewReader(b)); !errors.Is(e, errRender) {
			t.Fatal("bad QSF accepted", b)
		}
	}
	l.left = 1
	if e := l.sections(bytes.NewReader(block("Z80", 0, 2, 1, 2))); !errors.Is(e, errRender) {
		t.Fatal("exceeded expansion limit")
	}
}
