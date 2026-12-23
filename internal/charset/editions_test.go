package charset

import (
	"bytes"
	"encoding/binary"
	"testing"
	"unicode/utf8"
)

func TestGBEditions(t *testing.T) {
	probe := []byte{0xa8, 0xbc, 0x81, 0x35, 0xf4, 0x37, 0xa6, 0xd9, 0x84, 0x31, 0x82, 0x36, 0xfe, 0x59, 0x82, 0x35, 0x90, 0x37}
	for name, want := range map[string]string{
		"GB18030:2000": "\ue7c7ḿ\ue78d\ufe10\ue81e\u9fb4",
		"GB18030-2005": "ḿ\ue7c7\ue78d\ufe10\ue81e\u9fb4",
		"GB18030-2022": "ḿ\ue7c7\ufe10\ue78d\u9fb4\ue81e",
	} {
		t.Run(name, func(t *testing.T) {
			got, _, err := Decode(probe, name, 100)
			if err != nil || string(got) != want {
				t.Fatalf("%U %v", []rune(string(got)), err)
			}
			c := Codec(name)
			for _, bad := range [][]byte{{0x80}, {0xff}, {0x81, 0x7f}, {0x81, 0x30, 0x81}, {0x85, 0x30, 0x81, 0x30}, {0xe3, 0x32, 0x9a, 0x36}} {
				if _, e := c.NewDecoder().Bytes(bad); e == nil {
					t.Fatalf("invalid %x", bad)
				}
			}
			// All 63,360 non-ASCII BMP positions plus supplementary limits.
			buf := make([]byte, 0, 210000)
			for i := 0x81; i <= 0xfe; i++ {
				for j := 0x40; j <= 0xfe; j++ {
					if j != 127 {
						buf = append(buf, byte(i), byte(j))
					}
				}
			}
			for i := 0; i < 39420; i++ {
				buf = append(buf, byte(i/12600+129), byte(i/1260%10+48), byte(i/10%126+129), byte(i%10+48))
			}
			buf = binary.BigEndian.AppendUint32(buf, 0x90308130)
			buf = binary.BigEndian.AppendUint32(buf, 0xe3329a35)
			text, e := c.NewDecoder().Bytes(buf)
			if e != nil || utf8.RuneCount(text) != 63362 {
				t.Fatal(utf8.RuneCount(text), e)
			}
			raw, e := c.NewEncoder().Bytes(text)
			if e != nil || !bytes.Equal(raw, buf) {
				t.Fatal("round trip", e, len(raw), len(buf))
			}
		})
	}
}

func TestLocalSingleBytePages(t *testing.T) {
	for key, data := range pageData {
		if utf8.RuneCountInString(data) != 256 {
			t.Fatal(key, "incomplete table")
		}
		c := singleByte(key)
		dec, enc := c.NewDecoder(), c.NewEncoder()
		for i, want := range []rune(data) {
			got, e := dec.Bytes([]byte{byte(i)})
			if want == utf8.RuneError {
				if e == nil {
					t.Fatalf("%s accepts unassigned %02x", key, i)
				}
				continue
			}
			if e != nil || string(got) != string(want) {
				t.Fatal(key, i, e)
			}
			raw, e := enc.Bytes(got)
			if e != nil || len(raw) != 1 {
				t.Fatal(key, i, e)
			}
			if test, e := dec.Bytes(raw); e != nil || !bytes.Equal(test, got) {
				t.Fatal(key, i, e)
			}
		}
		if _, e := enc.String("🎧"); e == nil {
			t.Fatal(key, "silent replacement")
		}
	}
}
