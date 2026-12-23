package media

import (
	"bytes"
	"math"
	"os"
	"testing"
)

func checkCompanionRoundTrip(t *testing.T, path string) Record {
	t.Helper()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Read(path)
	if err != nil || r.Codec == "" || !MayHaveCompanion(path) {
		t.Fatal(path, r.Codec, err)
	}
	checkEmbeddedFixture(t, r, before)
	s, e := Probe(path)
	if e != nil || s.Title != r.Title || s.Rate != r.Rate || s.Millis != r.Millis {
		t.Fatal("probe mismatch", s, e)
	}
	next, rec, err := Save(t.Context(), r, Patch{Tags: Tags{"TITLE": {"星 🌠 夜"}, "LYRICS": {"[00:00.00]空"}}}, true)
	if err != nil || next.Title != "星 🌠 夜" || !next.HasLyrics {
		t.Fatal("save", err, next.Summary)
	}
	if next.ExternalTags() {
		still, e := os.ReadFile(path)
		if e != nil || !bytes.Equal(still, before) || rec.Backup != backupPath(TagPath(path)) {
			t.Fatal("unexpected source change", e)
		}
	} else if rec.Backup != backupPath(path) {
		t.Fatal("wrong audio receipt")
	}
	back, err := Restore(rec)
	if err != nil || back.Revision != r.Revision {
		t.Fatal("restore", err)
	}
	raw, e := os.ReadFile(path)
	if e != nil || !bytes.Equal(raw, before) {
		t.Fatal("source changed", e)
	}
	return r
}

func TestStudioPCM(t *testing.T) {
	makeSamples := func(prefix []byte, word []byte) []byte { return append(prefix, bytes.Repeat(word, 800)...) }
	for ext := range studioReaders {
		t.Run(ext, func(t *testing.T) {
			var raw []byte
			switch ext {
			case "SOX":
				b := make([]byte, 32)
				copy(b, ".SoX")
				le.PutUint32(b[4:], 28)
				le.PutUint64(b[8:], 800)
				le.PutUint64(b[16:], math.Float64bits(8000))
				b[24] = 1
				raw = makeSamples(b, []byte{0, 0, 0, 64})
			case "IRCAM", "SF", "SNDF":
				b := make([]byte, 1024)
				copy(b, "\x00\x01\xa3\x64")
				be.PutUint32(b[4:], math.Float32bits(8000))
				b[11] = 1
				b[15] = 2
				raw = makeSamples(b, []byte{64, 0})
			case "RSO":
				raw = makeSamples([]byte{1, 0, 3, 32, 31, 64, 0, 0}, []byte{192})
			case "AVR":
				b := make([]byte, 128)
				copy(b, "2BITTest")
				b[15], b[16], b[17] = 16, 255, 255
				be.PutUint32(b[22:], 8000)
				be.PutUint32(b[26:], 800)
				raw = makeSamples(b, []byte{64, 0})
			case "PVF":
				raw = makeSamples([]byte("PVF1\n1 8000 16\n"), []byte{64, 0})
			case "SDX":
				b := make([]byte, 32)
				copy(b, "SDX:\x1a\x01\x00")
				b[11] = 16
				le.PutUint32(b[12:], 8000)
				raw = makeSamples(b, []byte{0, 192})
			case "WVE":
				b := make([]byte, 32)
				copy(b, "ALawSoundFile**\x00\x0f\x10")
				be.PutUint32(b[18:], 800)
				b[25] = 1
				raw = makeSamples(b, []byte{0xaa})
			default:
				h := make([]byte, 1024)
				copy(h, "NIST_1A\n   1024\nsample_count -i 800\nsample_n_bytes -i 2\nchannel_count -i 1\nsample_rate -i 8000\nsample_byte_format -s2 01\nsample_coding -s3 pcm\nend_head\n")
				raw = makeSamples(h, []byte{0, 64})
			}
			path := fixture(t, ext, raw)
			r := checkCompanionRoundTrip(t, path)
			if r.Rate != 8000 || r.Channels != 1 || r.Millis != 100 {
				t.Fatal(r.Summary)
			}
			f, e := os.Open(path)
			if e != nil {
				t.Fatal(e)
			}
			defer f.Close()
			d, e := OpenPCM(f)
			if e != nil || d.Len() != 800 {
				t.Fatal(e)
			}
			buf := make([]float32, 3)
			n, e := d.Read(buf)
			if e != nil || n != 3 || buf[0] == 0 || ext != "WVE" && buf[0] != 0.5 {
				t.Fatal(n, e, buf)
			}
			if e = d.SetPosition(799); e != nil {
				t.Fatal(e)
			}
			n, e = d.Read(buf)
			if e != nil || n != 1 || buf[0] != buf[1] {
				t.Fatal(n, e, buf)
			}
			if _, e := Probe(fixture(t, ext, raw[:len(raw)-1])); e == nil {
				t.Fatal("accepted short payload")
			}
		})
	}
}
