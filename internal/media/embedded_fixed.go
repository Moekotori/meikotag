package media

import (
	"bytes"
	"os"
	"strconv"
	"strings"
)

type tagSlot struct {
	key      string
	at, size int
}

// Only fields defined as metadata belong here. Playback speed, track
// counts, flags and sample names can influence rendering.
var fixedTagSlots = func() map[string][]tagSlot {
	m := make(map[string][]tagSlot)
	add := func(exts string, at, n int, other ...tagSlot) {
		for ext := range strings.FieldsSeq(exts) {
			m[ext] = append([]tagSlot{{"TITLE", at, n}}, other...)
		}
	}
	add("MOD NST WOW STM STX MTN ICE", 0, 20)
	add("XM", 17, 20)
	add("S3M PTM", 0, 28)
	add("IT MPTM", 4, 26)
	add("MTM", 4, 20)
	add("669", 2, 36, tagSlot{"COMMENT", 38, 72})
	add("FAR", 4, 40)
	add("ULT", 15, 32)
	add("GDM", 4, 32, tagSlot{"ARTIST", 36, 32})
	add("IMF", 0, 32)
	add("DIGI", 610, 32)
	add("MDL", 11, 32, tagSlot{"ARTIST", 43, 20})
	add("EMOD", 22, 20, tagSlot{"ARTIST", 42, 20})
	add("AVR", 4, 8)
	add("VAG", 32, 16)
	add("AEA", 4, 256)
	add("GYM", 4, 32, tagSlot{"ALBUM", 36, 32}, tagSlot{"COPYRIGHT", 68, 32}, tagSlot{"COMMENT", 164, 256})
	for name, at := range map[string]int{"NSF": 14, "GBS": 16, "SID": 22} {
		add(name, at, 32, tagSlot{"ARTIST", at + 32, 32}, tagSlot{"COPYRIGHT", at + 64, 32})
	}
	m["DSS"] = []tagSlot{{"ARTIST", 12, 16}, {"COMMENT", 0x31e, 64}}
	m["DS2"] = m["DSS"]
	return m
}()

func slotChanges(f *os.File, old Record, p Patch, slots []tagSlot) ([]splice, error) {
	var parts []splice
	for _, s := range slots {
		value, ok := changedValue(p, s.key)
		if !ok {
			continue
		}
		if s.size <= 0 || s.size > 65536 || len(value) > s.size || strings.ContainsAny(value, "\r\n") || fixedField([]byte(value)) != value {
			return nil, errCompanion
		}
		at := int64(s.at)
		if at < 0 || at+int64(s.size) > old.Size {
			return nil, errLayout
		}
		previous, e := readAt(f, at, int64(s.size))
		if e != nil {
			return nil, e
		}
		if fixedField(previous) != old.Tags.First(s.key) {
			return nil, errCompanion
		}
		// Never overwrite opaque bytes following an early terminator.
		if _, tail, ok := bytes.Cut(previous, []byte{0}); ok && !wideBOM(previous) && len(bytes.Trim(tail, "\x00 ")) > 0 {
			return nil, errCompanion
		}
		data := make([]byte, s.size)
		if old.Format == "XM" || old.Format == "669" {
			for i := range data {
				data[i] = ' '
			}
		}
		copy(data, value)
		parts = append(parts, splice{at, at + int64(s.size), data})
	}
	if len(parts) != len(p.Tags) {
		return nil, errCompanion
	}
	return parts, nil
}

func fixedChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	if slots := fixedTagSlots[old.Format]; slots != nil {
		return slotChanges(f, old, p, slots)
	}
	b, e := readAt(f, 0, min(512, old.Size))
	if e != nil {
		return nil, e
	}
	title := func(at, n int64) ([]splice, error) {
		return slotChanges(f, old, p, []tagSlot{{"TITLE", int(at), int(n)}})
	}
	switch old.Format {
	case "AMF":
		if !bytes.HasPrefix(b, []byte("ASYLUM")) {
			return title(4, 32)
		}
	case "DBM":
		return title(16, int64(be.Uint32(b[12:])))
	case "DTM":
		return title(22, int64(be.Uint32(b[4:]))-14)
	case "SPC":
		if b[35] == 0x1b && len(bytes.Trim(b[46:211], "\x00")) == 0 {
			// A completely empty ID666 area can be initialized safely.
			parts, e := slotChanges(f, old, p, []tagSlot{{"TITLE", 46, 32}, {"ALBUM", 78, 32}, {"COMMENT", 126, 32}, {"ARTIST", 177, 32}})
			if e != nil {
				return nil, e
			}
			parts = append([]splice{{35, 36, []byte{0x1a}}}, parts...)
			if _, ok := p.Tags["ARTIST"]; ok {
				i := len(parts) - 1
				parts[i].start--
				parts[i].data = append([]byte{'0'}, parts[i].data...)
			}
			return parts, nil
		}
		if b[35] != 0x1a {
			return nil, errCompanion
		}
		at := 176
		if _, err := strconv.ParseUint(fixedField(b[169:172]), 10, 16); err == nil || b[176] >= '0' && b[176] <= '9' {
			at = 177
		}
		if v := p.Tags.First("ARTIST"); at == 176 && len(v) > 0 && v[0] >= '0' && v[0] <= '9' {
			return nil, errCompanion
		}
		return slotChanges(f, old, p, []tagSlot{{"TITLE", 46, 32}, {"ALBUM", 78, 32}, {"COMMENT", 126, 32}, {"ARTIST", at, 32}})
	case "FSB":
		if old.Tags.First("TRACKTOTAL") != "1" {
			break
		}
		switch b[3] {
		case '2':
			return title(18, 30)
		case '3':
			return title(26, 30)
		case '4':
			return title(50, 30)
		case '5':
			return bankName(f, b, p.Tags.First("TITLE"))
		}
	}
	return nil, errCompanion
}

// ZXAYEMUL string pointers are signed relative offsets. Append new strings
// instead of overwriting a potentially shared string or emulated program.
func ayChanges(_ *os.File, old Record, p Patch) ([]splice, error) {
	var parts []splice
	var data []byte
	for i, k := range []string{"ARTIST", "COMMENT"} {
		v, ok := changedValue(p, k)
		if !ok {
			continue
		}
		at := int64(12 + i*2)
		delta := old.Size + int64(len(data)) - at
		if delta > 32767 || len(v) >= 1024 || strings.ContainsAny(v, "\r\n") {
			return nil, errCompanion
		}
		parts = append(parts, splice{at, at + 2, be.AppendUint16(nil, uint16(delta))})
		data = append(append(data, v...), 0)
	}
	return append(parts, splice{old.Size, old.Size, data}), nil
}
