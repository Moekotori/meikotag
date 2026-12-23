package media

import (
	"strings"
	"testing"
)

func TestTrackerFiles(t *testing.T) {
	base := sampleGameMusic(t)
	for _, ext := range strings.Fields("mptm nst wow 669 stm stx far ptm amf ult gdm imf ice mtn digi mdl dtm dbm okt emod psm med mmd0 mmd1 mmd2 mmd3") {
		t.Run(ext, func(t *testing.T) {
			b := make([]byte, 4096)
			want := "Wind"
			switch ext {
			case "mptm":
				b = base["it"]
			case "nst":
				b = base["mod"]
			case "wow":
				copy(b, base["mod"])
			case "669":
				copy(b, "ifWind")
				b[111] = 1
			case "stm", "stx":
				copy(b, "Wind")
				copy(b[20:], "!Scream!")
				if ext == "stx" {
					copy(b[60:], "SCRM")
					b[32], b[48], b[52] = 4, 1, 1
				} else {
					copy(b[28:], []byte{26, 2, 2, 21, 96, 1, 64})
				}
			case "far":
				copy(b, "FAR\xfeWind")
				copy(b[44:], "\r\n\x1a")
				le.PutUint16(b[47:], 869)
				b[355] = 1
			case "ptm":
				copy(b, "Wind")
				b[28], b[32], b[36], b[38] = 26, 2, 1, 4
				copy(b[44:], "PTMF")
			case "amf":
				copy(b, "AMF\x0eWind")
				b[36], b[37], b[38], b[40] = 1, 1, 2, 4
			case "ult":
				copy(b, "MAS_UTrack_V004Wind")
			case "gdm":
				copy(b, "GDM\xfeWind")
				copy(b[71:], "GMFS")
				b[118], b[123] = 157, 158
			case "imf":
				copy(b, "Wind")
				copy(b[60:], "IM10")
				b[32], b[34], b[48], b[49] = 1, 1, 6, 125
			case "ice", "mtn":
				copy(b, "Wind")
				b[950], b[951] = 1, 4
				copy(b[1464:], "IT10")
			case "digi":
				copy(b, "DIGI Booster module")
				b[25] = 4
				copy(b[610:], "Wind")
			case "mdl":
				copy(b, "DMDL\x10IN")
				le.PutUint32(b[7:], 92)
				copy(b[11:], "Wind")
			case "dtm":
				copy(b, "D.T.")
				be.PutUint32(b[4:], 18)
				copy(b[22:], "Wind")
			case "dbm":
				copy(b, "DBM0")
				copy(b[8:], "NAME")
				be.PutUint32(b[12:], 44)
				copy(b[16:], "Wind")
				copy(b[60:], "INFO")
				be.PutUint32(b[64:], 10)
			case "okt":
				copy(b, "OKTASONGCMOD")
				be.PutUint32(b[12:], 8)
				copy(b[24:], "SAMP")
				be.PutUint32(b[28:], 1152)
				want = ""
			case "emod":
				copy(b, "FORM")
				be.PutUint32(b[4:], 4088)
				copy(b[8:], "EMODEMIC")
				be.PutUint32(b[16:], 44)
				copy(b[22:], "Wind")
			case "psm":
				copy(b, "PSM ")
				le.PutUint32(b[4:], 4084)
				copy(b[8:], "FILETITL\x04\x00\x00\x00WindSONG")
				le.PutUint32(b[28:], 4064)
			default:
				id := strings.ToUpper(ext)
				if id == "MED" {
					id = "MMD0"
				}
				copy(b, id)
				be.PutUint32(b[4:], 4096)
				be.PutUint32(b[8:], 52)
				be.PutUint32(b[16:], 900)
				be.PutUint32(b[32:], 1024)
				be.PutUint32(b[1068:], 2048)
				be.PutUint32(b[1072:], 4)
				copy(b[2048:], "Wind")
			}
			r := checkCompanionRoundTrip(t, fixture(t, ext, b))
			if r.Title != want || r.Channels != 0 {
				t.Fatal(r.Title, r.Channels)
			}
			if _, e := Probe(fixture(t, ext, b[:32])); e == nil {
				t.Fatal("truncated")
			}
		})
	}
}
