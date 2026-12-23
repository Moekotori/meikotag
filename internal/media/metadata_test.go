package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

func TestRevisionAcrossTextBlocks(t *testing.T) {
	// The first 4 KiB boundary splits a UTF-8 sequence. Existing recovery
	// records depend on the byte lengths and unbroken original byte stream.
	lyric := strings.Repeat("風", 3000)
	r := Record{Tags: Tags{"LYRICS": {lyric}}, Cover: []byte("art")}
	raw := le.AppendUint64(nil, 1)
	raw = le.AppendUint64(raw, 6)
	raw = append(raw, "LYRICS"...)
	raw = le.AppendUint64(raw, 1)
	raw = le.AppendUint64(raw, uint64(len(lyric)))
	raw = append(raw, lyric...)
	raw = le.AppendUint64(raw, 3)
	sum := sha256.Sum256(append(raw, "art"...))
	if metadataRevision(r) != hex.EncodeToString(sum[:16]) {
		t.Fatal("revision format changed")
	}
}

func TestSegmentedID3Save(t *testing.T) {
	// Spare capacity after the picture must not be used for the next frame.
	img := append(cover(t), bytes.Repeat([]byte{0x5a}, 9000)...)
	img = append(img, bytes.Repeat([]byte{0xcd}, 512)...)
	original := bytes.Clone(img)
	pics := PictureList{{Kind: 3, Data: img[:len(img)-512]}, {Kind: 4, Data: cover(t)}}
	text := strings.Repeat("海", 3001)
	for _, format := range []string{"mp3", "wav", "w64"} {
		t.Run(format, func(t *testing.T) {
			input := mp3Fixture(32 << 10)
			if format == "wav" {
				input = waveFixture("RIFF")
			} else if format == "w64" {
				input = waveFixture("riff")
			}
			path := fixture(t, format, input)
			r, err := Read(path)
			if err != nil {
				t.Fatal(err)
			}
			p := pics.Patch()
			p.Tags = Tags{"LYRICS": {text}, "TITLE": {"before"}}
			r, _, err = Save(t.Context(), r, p, true)
			if err != nil || !bytes.Equal(img, original) {
				t.Fatal("first save or picture ownership", err)
			}
			prior, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			r, rec, err := Save(t.Context(), r, Patch{Tags: Tags{"TITLE": {"after"}}}, true)
			if err != nil || r.Title != "after" || r.Tags.First("LYRICS") != text {
				t.Fatal("title edit", err)
			}
			got, err := ReadPictures(t.Context(), r)
			if err != nil || !got.Equal(pics) {
				t.Fatal("lost pictures", err)
			}
			if backup, err := os.ReadFile(rec.Backup); err != nil || !bytes.Equal(backup, prior) {
				t.Fatal("backup changed", err)
			}
		})
	}
}

func TestCommentBlockEdits(t *testing.T) {
	block := func(entries ...string) []byte {
		b := le.AppendUint32([]byte{0, 0, 0, 0}, 3)
		b = le.AppendUint32(append(b, "abc"...), uint32(len(entries)))
		for _, entry := range entries {
			b = append(le.AppendUint32(b, uint32(len(entry))), entry...)
		}
		b = append(b, 0, 1, 2, 0xff)
		be.PutUint32(b, 4<<24|uint32(len(b)-4))
		return b
	}
	for _, title := range []string{"", "a", "1234567", strings.Repeat("雪", 5000)} {
		in := block("Title=old", "opaque", "TITLE=x", "artist=A")
		keep := []string{"opaque", "artist=A"}
		var values []string
		if title != "" {
			values = []string{title}
			keep = append(keep, "TITLE="+title)
		}
		got, err := editCommentBlock(in[:len(in):len(in)], Patch{Tags: Tags{"TITLE": values}})
		if err != nil || !bytes.Equal(got, block(keep...)) {
			t.Fatal("comment length, order or suffix", len(title), err)
		}
	}
	if _, err := editCommentBlock(block("Title=x", "coverart=a"), Patch{ChangeCover: true}); err == nil {
		t.Fatal("legacy artwork guard")
	}
}

func TestMPEGFieldWindow(t *testing.T) {
	p := Patch{Tags: Tags{"TITLE": {"曲名"}, "ARTIST": {"A", "B"}, "LYRICS": {strings.Repeat("x", 1<<20)},
		"COMMENT": {"notes"}, "ZZZ": {"later"}}, ChangeCover: true, Cover: cover(t)}
	parts, err := (idTag{version: 4}).apply(p)
	if err != nil {
		t.Fatal(err)
	}
	data := append(bytes.Join(parts, nil), mp3Fixture(32<<10)...)
	for _, mode := range []id3ScanMode{scanSummary, scanFieldsAndStream, scanFields} {
		src := &countedFile{ReaderAt: bytes.NewReader(data)}
		r := Record{Summary: Summary{Format: "MP3", Stamp: Stamp{Size: int64(len(data))}}, Tags: Tags{}}
		if err := scanMPEG(src, &r, mode); err != nil || src.n > 18<<10 || r.Tags.First("TITLE") != "曲名" || len(r.Tags["ARTIST"]) != 2 {
			t.Fatal(mode, err, src.n, r.Tags)
		}
		if mode != scanFields && (!r.HasCover || !r.HasLyrics || r.Rate != 44100) {
			t.Fatal(mode, r.Summary)
		}
		if mode != scanSummary && (r.Tags.First("COMMENT") != "notes" || r.Tags.First("ZZZ") != "later") {
			t.Fatal(mode, r.Tags)
		}
	}
}
