package media

import (
	"strings"
	"testing"
)

func TestLegacyAudio(t *testing.T) {
	for _, ext := range strings.Fields("ofr ofs la rka rk bonk shn acm vqf 8svx 16sv iff") {
		t.Run(ext, func(t *testing.T) {
			b := make([]byte, 256)
			switch ext {
			case "ofr", "ofs":
				copy(b, "OFR ")
				le.PutUint32(b[4:], 15)
				le.PutUint32(b[8:], 8820)
				b[14], b[15] = 2, 1
				le.PutUint32(b[16:], 44100)
			case "rka", "rk":
				copy(b, "RKA7")
				le.PutUint32(b[4:], 17640)
				le.PutUint32(b[8:], 44100)
				b[12], b[13], b[15] = 2, 16, 2
			case "la":
				copy(b, "LA04")
				le.PutUint32(b[4:], 17676)
				copy(b[8:], "WAVE")
				le.PutUint32(b[12:], 24)
				le.PutUint32(b[49:], uint32(len(b)))
				copy(b[16:], "fmt ")
				le.PutUint32(b[20:], 16)
				b[24], b[26], b[36], b[38] = 1, 2, 4, 16
				le.PutUint32(b[28:], 44100)
				le.PutUint32(b[40:], 8820)
			case "bonk":
				copy(b, "\x00BONK")
				le.PutUint32(b[6:], 8820)
				le.PutUint32(b[10:], 44100)
				b[14], b[17], b[19], b[20] = 2, 8, 2, 4
			case "shn":
				copy(b, "ajkg\x00\x99") // type 3, two channels, default block size
			case "acm":
				be.PutUint32(b, 0x97280301)
				le.PutUint32(b[4:], 8820)
				le.PutUint16(b[8:], 2)
				le.PutUint16(b[10:], 44100)
				le.PutUint16(b[12:], 0x1004)
			case "vqf":
				copy(b, "TWIN97012000")
				be.PutUint32(b[12:], 32)
				copy(b[16:], "COMM")
				be.PutUint32(b[20:], 12)
				be.PutUint32(b[24:], 1)
				be.PutUint32(b[28:], 16)
				be.PutUint32(b[32:], 44)
				copy(b[36:], "NAME\x00\x00\x00\x04SongDATA")
				b = b[:252]
			case "8svx", "16sv", "iff":
				b = make([]byte, 48+4410)
				copy(b, "FORM")
				copy(b[8:], "8SVXVHDR")
				if ext == "16sv" {
					copy(b[8:], "16SV")
					b = append(b, make([]byte, 4410)...)
				}
				be.PutUint32(b[4:], uint32(len(b)-8))
				be.PutUint32(b[16:], 20)
				be.PutUint16(b[32:], 44100)
				copy(b[40:], "BODY")
				be.PutUint32(b[44:], uint32(len(b)-48))
			}
			r := checkCompanionRoundTrip(t, fixture(t, ext, b))
			if ext == "shn" {
				if r.Channels != 2 || r.Bits != 16 || r.Rate != 0 {
					t.Fatal(r.Summary)
				}
			} else if r.Rate != 44100 || r.Millis != 100 {
				t.Fatal(r.Summary)
			}
			if ext == "vqf" && r.Title != "Song" {
				t.Fatal(r.Title)
			}
		})
	}
}
