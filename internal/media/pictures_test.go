package media

import (
	"bytes"
	"encoding/base64"
	"io"
	"testing"
)

type countedFile struct {
	io.ReaderAt
	n int
}

func (f *countedFile) ReadAt(p []byte, off int64) (int, error) {
	n, e := f.ReaderAt.ReadAt(p, off)
	f.n += n
	return n, e
}

func TestCoverOnlyID3(t *testing.T) {
	frame := func(id string, payload []byte) []byte {
		b := be.AppendUint32([]byte(id), uint32(len(payload)))
		return append(append(b, 0, 0), payload...)
	}
	img := cover(t)
	back := append([]byte("\x00image/jpeg\x00\x04\x00"), make([]byte, 1<<20)...)
	front := append([]byte("\x01image/png\x00\x03\xff\xfe\x00\x00"), img...)
	frames := append(frame("APIC", back), frame("USLT", make([]byte, 2<<20))...)
	frames = append(frames, frame("APIC", front)...)
	tag := append(append([]byte("ID3\x03\x00\x00"), syncBytes(len(frames))...), frames...)
	f := &countedFile{ReaderAt: bytes.NewReader(tag)}
	var got Record
	if e := scanID3(f, 0, int64(len(tag)), &got, true); e != nil || !bytes.Equal(got.Cover, img) || f.n > 32<<10 {
		t.Fatalf("ID3 read %d error %v", f.n, e)
	}
	t.Logf("ID3 cover %d / %d bytes read", f.n, len(tag))
	full := Record{Tags: Tags{}}
	if _, e := parseID3(tag, &full, true); e != nil || !bytes.Equal(got.Cover, full.Cover) {
		t.Fatalf("cover mismatch %v", e)
	}
}

func TestScanLargeComments(t *testing.T) {
	img := cover(t)
	meta := make([]byte, 8)
	le.PutUint32(meta[4:], 4)
	for _, s := range [][]byte{[]byte("ARTIST=夏"), append([]byte("LYRICS="), bytes.Repeat([]byte{'x'}, 2<<20)...), []byte("TITLE=海"), []byte("ALBUM=海岸")} {
		meta = append(le.AppendUint32(meta, uint32(len(s))), s...)
	}
	comment, _ := flacBlock(4, meta)
	back, _ := flacBlock(6, be.AppendUint32(make([]byte, 1<<20), 4))
	front, _ := (Picture{Kind: 3, Data: img}).flacBlock()
	front[0] |= 128
	song := bytes.Join([][]byte{flacFixture()[:42], comment, back, front, sound}, nil)
	for _, mode := range []string{"summary", "thumb", "full"} {
		r := Record{Tags: Tags{}}
		r.Size = int64(len(song))
		f := &countedFile{ReaderAt: bytes.NewReader(song)}
		err := flacBlocks(f, &r, mode == "full", mode == "thumb")
		if err != nil || !r.HasCover {
			t.Fatalf("%s error %v", mode, err)
		}
		if mode != "full" && f.n > 48<<10 {
			t.Fatalf("%s excessive read %d", mode, f.n)
		}
		if mode != "thumb" && (!r.HasLyrics || r.Tags.First("ARTIST") != "夏" || r.Tags.First("ALBUM") != "海岸" || r.Tags.First("TITLE") != "海") {
			t.Fatal(mode)
		}
		if mode != "summary" && (r.CoverIndex != 1 || !bytes.Equal(r.Cover, img)) {
			t.Fatal(mode)
		}
		if mode == "full" && len(r.Tags.First("LYRICS")) != 2<<20 {
			t.Fatal("full lyric lost")
		}
		t.Logf("FLAC %s %d / %d bytes read", mode, f.n, len(song))
	}
	embedded := []byte("COVERART=" + base64.StdEncoding.EncodeToString(img))
	small := le.AppendUint32(make([]byte, 4), 1)
	small = append(le.AppendUint32(small, uint32(len(embedded))), embedded...)
	block, _ := flacBlock(132, small)
	path := fixture(t, "flac", bytes.Join([][]byte{flacFixture()[:42], block, sound}, nil))
	if got, err := ReadCover(path); err != nil || !bytes.Equal(got, img) {
		t.Fatal("Base64 cover fallback", err)
	}
}
