package media

import (
	"bytes"
	"testing"
)

func portableFixture(t *testing.T, ext string) []byte {
	t.Helper()
	b := make([]byte, 2048)
	switch ext {
	case "oma", "aa3", "omg":
		b = make([]byte, 96+4410*4)
		copy(b, "EA3\x01\x00\x60\xff\xff")
		b[32], b[34] = 4, 40
	case "at3", "atrac", "atrac3", "at3p", "at9", "xma", "xma2", "xwma", "qcp":
		copy(b, "RIFF")
		le.PutUint32(b[4:], uint32(len(b)-8))
		copy(b[8:], "WAVEfmt ")
		le.PutUint32(b[16:], 112)
		copy(b[132:], "data")
		le.PutUint32(b[136:], uint32(len(b)-140))
		p := b[20:132]
		le.PutUint16(p, 0x270)
		p[2] = 2
		le.PutUint32(p[4:], 44100)
		switch ext {
		case "at3p", "at9":
			le.PutUint16(p, 0xfffe)
			p[16] = 22
			copy(p[24:], "\xbf\xaa\x23\xe9\x58\xcb\x71\x44\xa1\x19\xff\xfa\x01\xe4\xce\x62")
			if ext == "at9" {
				copy(p[24:], "\x47\xe1\x42\xd2\x36\xba\x8d\x4d\x88\xfc\x61\x65\x4f\x8c\x83\x6c")
			}
		case "xma2":
			le.PutUint16(p, 0x166)
			le.PutUint32(p[24:], 4410)
		case "xma":
			le.PutUint16(p, 0x165)
			le.PutUint32(p[16:], 44100)
			p[29] = 2
		case "xwma":
			copy(b[8:], "XWMA")
			le.PutUint16(p, 0x161)
		case "qcp":
			copy(b[8:], "QLCM")
			p[0], p[1] = 1, 0
			le.PutUint16(p[106:], 8000)
		}
	case "qoa":
		b = b[:40]
		copy(b, "qoaf")
		be.PutUint32(b[4:], 20)
		be.PutUint32(b[8:], 1<<24|8000)
		be.PutUint16(b[12:], 20)
		be.PutUint16(b[14:], 32)
	case "thd":
		b = b[:64]
		be.PutUint16(b, 32)
		be.PutUint32(b[4:], 0xf8726fba)
		b[11] = 1
	case "msbc":
		b = bytes.Repeat(append([]byte{173}, make([]byte, 56)...), 5)
	case "loas":
		b = bytes.Repeat([]byte{0x56, 0xe0, 5, 0x20, 0, 0x12, 0x10, 0}, 5)
	case "ac4":
		b = bytes.Repeat([]byte{0xac, 0x40, 0, 6, 0, 0, 0, 0, 0, 0}, 5)
	case "dtshd", "dtsma", "dtshr":
		copy(b, "DTSHDHDR")
		be.PutUint64(b[8:], 16)
		copy(b[32:], "STRMDATA")
		be.PutUint64(b[40:], 2000)
		be.PutUint32(b[48:], 0x64582025)
	case "dss":
		copy(b, "\x02dss")
	case "ds2":
		copy(b, "\x03ds2")
		b[1540] = 6
	case "aea":
		b = make([]byte, 2048+212*2)
		le.PutUint32(b, 2048)
		b[264] = 2
	case "ra":
		copy(b, ".ra\xfd\x00\x03\x00\x10")
	case "tun":
		copy(b, "ALP \x08\x00\x00\x00ADPCM\x00\x00\x01")
	case "smaf":
		copy(b, "MMMD")
		be.PutUint32(b[4:], uint32(len(b)-8))
		copy(b[8:], "CNTI\x00\x00\x00\x05")
		copy(b[21:], "ATR\x00")
		be.PutUint32(b[25:], uint32(len(b)-29))
		b[31] = 0x11
		copy(b[35:], "Awa\x01")
		be.PutUint32(b[39:], uint32(len(b)-43))
	case "vag":
		copy(b, "VAGp")
		be.PutUint32(b[12:], 2000)
		be.PutUint32(b[16:], 44100)
	case "xvag":
		copy(b, "XVAG")
		be.PutUint32(b[4:], 64)
		copy(b[32:], "fmat")
		be.PutUint32(b[40:], 2)
		be.PutUint32(b[48:], 4410)
		be.PutUint32(b[56:], 44100)
	case "msf":
		copy(b, "MSF\x00")
		be.PutUint32(b[8:], 2)
		be.PutUint32(b[12:], 1984)
		be.PutUint32(b[16:], 44100)
	case "rsd":
		copy(b, "RSD4PCM ")
		le.PutUint32(b[8:], 2)
		le.PutUint32(b[16:], 44100)
	default:
		t.Fatal(ext)
	}
	return b
}

func TestPortableFormats(t *testing.T) {
	for _, ext := range []string{"oma", "aa3", "omg", "at3", "atrac", "atrac3", "at3p", "at9", "xma", "xma2", "xwma", "qcp", "qoa", "msbc", "loas", "thd", "ac4", "dtshd", "dtsma", "dtshr", "dss", "ds2", "aea", "ra", "tun", "smaf", "vag", "xvag", "msf", "rsd"} {
		t.Run(ext, func(t *testing.T) {
			b := portableFixture(t, ext)
			r := checkCompanionRoundTrip(t, fixture(t, ext, b))
			if ext == "oma" && (r.Rate != 44100 || r.Channels != 2 || r.Millis != 100) {
				t.Fatal(r.Summary)
			}
			if _, e := Read(fixture(t, ext, b[:11])); e == nil {
				t.Fatal("accepted truncated header")
			}
		})
	}
	b := portableFixture(t, "oma")
	b[6] = 0
	if _, e := Read(fixture(t, "oma", b)); e == nil {
		t.Fatal("protected stream")
	}
}
