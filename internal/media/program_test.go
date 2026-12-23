package media

import (
	"hash/crc32"
	"os"
	"strings"
	"testing"
)

func TestPSFPrograms(t *testing.T) {
	for format, version := range psfVersions {
		t.Run(format, func(t *testing.T) {
			ext := strings.ToLower(format)
			if format == dreamcast {
				ext = "dsf"
			}
			b := make([]byte, 16)
			copy(b, "PSF")
			b[3] = version
			if !strings.HasPrefix(format, "MINI") {
				// A zlib stream encoding an empty program.
				program := []byte{0x78, 0x9c, 3, 0, 0, 0, 0, 1}
				le.PutUint32(b[8:], uint32(len(program)))
				le.PutUint32(b[12:], crc32.ChecksumIEEE(program))
				b = append(b, program...)
			}
			b = append(b, "[TAG]_lib=../missing.psflib\n_utf8=1\ntitle=夜空\nartist=空\ngame=星\nlength=1:02.34\nfade=6.0\n"...)
			path := fixture(t, ext, b)
			r := checkCompanionRoundTrip(t, path)
			if r.Format != format || r.Title != "夜空" || r.Artist != "空" || r.Album != "星" || r.Millis != 68340 || !r.SoundProgram() || r.SupportsSYLT() {
				t.Fatal(r.Summary)
			}
			if _, e := ReadCover(path); e != nil {
				t.Fatal(e)
			}
			b[12] ^= 1
			if _, e := Probe(fixture(t, ext, b)); e == nil {
				t.Fatal("accepted incorrect CRC")
			}
		})
	}
	path := fixture(t, "dsf", dsfFixture())
	r, e := Read(path)
	if e != nil || r.ExternalTags() || r.Format != "DSF" || r.SoundProgram() {
		t.Fatal("native DSF", e, r.Format)
	}
	if _, e := sideVersion(path, TagPath(path)); e == nil {
		t.Fatal("accepted native DSF as PSF")
	}
	b := []byte("PSF\x12\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00[TAG]_lib=base.dsflib\n")
	if e := os.WriteFile(path, b, 0600); e != nil {
		t.Fatal(e)
	}
	if _, _, e := Save(t.Context(), r, Patch{Tags: Tags{"TITLE": {"stale"}}}, true); e == nil {
		t.Fatal("stale DSF write")
	}
}

func TestChipContainers(t *testing.T) {
	for _, ext := range strings.Fields("ay hes kss gym sap hca fsb bwav brwav bfwav bcwav rwav cwav fwav brstm bcstm bfstm") {
		t.Run(ext, func(t *testing.T) {
			b := make([]byte, 1024)
			switch ext {
			case "ay":
				copy(b, "ZXAYEMUL")
				b[19] = 2
			case "hes":
				copy(b, "HESM")
				copy(b[16:], "DATA")
				le.PutUint32(b[20:], 992)
			case "kss":
				copy(b, "KSSX")
				le.PutUint16(b[6:], 1008)
			case "gym":
				copy(b, "GYMXTitle")
			case "sap":
				copy(b, "SAP\r\nNAME \"Song\"\r\nTYPE B\r\nTIME 1:30\r\n\xff\xff\x00\x20\xff\x20")
			case "hca":
				copy(b, "HCA\x00\x02\x00\x00\x40fmt\x00")
				be.PutUint32(b[12:], 2<<24|48000)
				be.PutUint32(b[16:], 4)
				copy(b[24:], "comp")
				be.PutUint16(b[28:], 240)
				be.PutUint16(b[62:], hcaCRC(b[:62]))
			case "fsb":
				copy(b, "FSB5")
				le.PutUint32(b[4:], 1)
				le.PutUint32(b[8:], 1)
				le.PutUint32(b[12:], 8)
				le.PutUint32(b[20:], 956)
				le.PutUint32(b[24:], 2)
				le.PutUint64(b[60:], uint64(239)<<34|1<<5|8<<1)
			case "bwav":
				copy(b, "BWAV\xff\xfe")
				b[14] = 1
				le.PutUint32(b[20:], 32000)
				le.PutUint32(b[28:], 256)
				le.PutUint32(b[68:], 128)
			default:
				id := strings.TrimPrefix(strings.ToUpper(ext), "B")
				copy(b, id)
				var order byteOrder = le
				if id[0] == 'R' {
					order = be
					be.PutUint32(b[8:], 1024)
					be.PutUint16(b[12:], 64)
					be.PutUint16(b[14:], 3)
					be.PutUint32(b[16:], 64)
					be.PutUint32(b[24:], 256)
					be.PutUint32(b[32:], 256)
				} else {
					le.PutUint16(b[6:], 64)
					le.PutUint32(b[12:], 1024)
					le.PutUint16(b[16:], 2)
					le.PutUint16(b[20:], 0x4000)
					le.PutUint16(b[32:], 0x4002)
					if id[1] == 'W' {
						le.PutUint16(b[20:], 0x7000)
						le.PutUint16(b[32:], 0x7001)
					}
					le.PutUint32(b[24:], 64)
					le.PutUint32(b[28:], 192)
					le.PutUint32(b[36:], 256)
					le.PutUint32(b[40:], 768)
				}
				order.PutUint16(b[4:], 0xfeff)
				copy(b[64:], "INFO")
				if id == "RSTM" {
					copy(b[64:], "HEAD")
				}
				order.PutUint32(b[68:], 192)
				copy(b[256:], "DATA")
				order.PutUint32(b[260:], 768)
				if id[1] == 'S' {
					b[98] = 1
					order.PutUint16(b[100:], 32000)
					order.PutUint32(b[108:], 256)
				} else {
					b[74] = 1
					order.PutUint16(b[76:], 32000)
					order.PutUint32(b[84:], 256)
					order.PutUint32(b[92:], 1)
				}
			}
			r := checkCompanionRoundTrip(t, fixture(t, ext, b))
			if (strings.HasSuffix(ext, "wav") || strings.HasSuffix(ext, "stm")) && (r.Millis != 8 || r.Rate != 32000) {
				t.Fatal(r.Summary)
			}
			if ext == "fsb" && (r.Rate != 44100 || r.Channels != 2) || ext == "sap" && r.Millis != 90000 {
				t.Fatal(r.Summary)
			}
		})
	}
	b := make([]byte, 2048)
	copy(b, "FSB4")
	le.PutUint32(b[4:], 2)
	le.PutUint32(b[8:], 160)
	le.PutUint32(b[12:], 1840)
	le.PutUint16(b[48:], 80)
	le.PutUint16(b[128:], 80)
	if r := checkCompanionRoundTrip(t, fixture(t, "fsb", b)); r.Tags.First("TRACKTOTAL") != "2" || r.Millis != 0 {
		t.Fatal(r.Summary)
	}
}
