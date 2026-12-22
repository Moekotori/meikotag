package media

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMatroskaRoundTrip(t *testing.T) {
	if os.Getenv("MEIKOTAG_INTEROP") != "1" {
		t.Skip("set MEIKOTAG_INTEROP=1 to generate audio")
	}
	for _, ext := range []string{"mka", "webm", "weba"} {
		t.Run(ext, func(t *testing.T) {
			mux := "webm"
			if ext == "mka" {
				mux = "matroska"
			}
			path := filepath.Join(t.TempDir(), "测试."+ext)
			ff := func(args ...string) []byte {
				t.Helper()
				b, e := exec.CommandContext(t.Context(), "ffmpeg", append([]string{"-v", "error", "-nostdin"}, args...)...).CombinedOutput()
				if e != nil {
					t.Fatal(e, string(b))
				}
				return b
			}
			ff("-f", "lavfi", "-i", "sine=frequency=453:duration=0.29", "-metadata", "title=原作", "-metadata", "track=03", "-metadata", "artist=Alice", "-metadata", "lyrics=old", "-c:a", "libopus", "-f", mux, path)
			decode := func() []byte { return ff("-i", path, "-map", "0:a:0", "-f", "s32le", "-") }
			before := decode()
			r, e := Read(path)
			if e != nil || r.Title != "原作" || r.Artist != "Alice" || r.Rate != 48000 || r.Codec != "OPUS" || !r.HasLyrics || r.Tags.First("TRACKNUMBER") != "03" {
				t.Fatal(e, r.Summary, r.Tags)
			}
			text := strings.Repeat("[00:01.520]空\n", 500)
			p := Patch{Tags: Tags{"TITLE": {"繁星与海，遥远的旅途"}, "LYRICS": {text}, "LYRICS:TRANSLATION": {"Sea"}, "ALBUM": {"记录"}}}
			if ext == "mka" {
				p.ChangeCover = true
				p.Cover = cover(t)
			}
			r, receipt, e := Save(t.Context(), r, p, true)
			if e != nil {
				t.Fatal(e)
			}
			if s, e := Probe(path); e != nil || !s.HasLyrics || s.Title != r.Title || r.HasCover != p.ChangeCover || s.HasCover != r.HasCover {
				t.Fatal(s, e)
			}
			if pic, e := ReadCover(path); e != nil || !bytes.Equal(pic, p.Cover) {
				t.Fatal(e, len(pic))
			}
			got, e := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-of", "json", "-show_entries", "format_tags", path).Output()
			var meta struct {
				Format struct{ Tags map[string]string }
			}
			if e != nil || json.Unmarshal(got, &meta) != nil {
				t.Fatal(e, string(got))
			}
			tags := map[string]string{}
			for k, v := range meta.Format.Tags {
				tags[strings.ToUpper(k)] = v
			}
			if tags["TITLE"] != r.Title || tags["LYRICS"] != text || tags["ARTIST"] != "Alice" {
				t.Fatalf("external read title=%s len=%d artist=%s", tags["TITLE"], len(tags["LYRICS"]), tags["ARTIST"])
			}
			if !bytes.Equal(before, decode()) {
				t.Fatal("audio changed")
			}
			if _, e = os.Stat(receipt.Backup); e != nil {
				t.Fatal(e)
			}
			initial := r.Size
			for _, n := range []int{300, 5000, 120, 8000, 0} {
				r, _, e = Save(t.Context(), r, Patch{Tags: Tags{"LYRICS": {text + strings.Repeat("z", n)}}}, false)
				if e != nil || r.Size > initial+int64(n)+12 || !bytes.Equal(r.Cover, p.Cover) {
					t.Fatalf("repeated edit n=%d size=%d initial=%d err=%v", n, r.Size, initial, e)
				}
			}
			r, _, e = Save(t.Context(), r, Patch{Tags: Tags{"TITLE": nil, "LYRICS": nil, "LYRICS:TRANSLATION": nil, "ARTIST": {"Alice", "Bob"}}, ChangeCover: p.ChangeCover}, false)
			if e != nil || r.HasLyrics || r.HasCover || r.Title != "" || r.Artist != "Alice / Bob" || !bytes.Equal(before, decode()) {
				t.Fatal(r.Summary, e)
			}
		})
	}
}

func TestMatroskaAttachmentSafety(t *testing.T) {
	var data []byte
	for _, name := range []string{"artist.jpg", "booklet.png", "map.jpg"} {
		v := ebEncode(0x466e, []byte(name))
		v = append(v, ebEncode(0x4660, []byte("image/jpeg"))...)
		v = append(v, ebEncode(0x465c, []byte("other picture"))...)
		data = append(data, ebEncode(0x61a7, v)...)
	}
	slot := ebRange{id: mkFiles, end: int64(len(data))}
	m := mkIndex{slots: map[uint32]ebRange{mkFiles: slot}, cover: -1}
	var r Record
	if err := m.readCover(bytes.NewReader(data), slot, &r, true); err != nil || r.HasCover || m.cover != -1 {
		t.Fatal(err, r.HasCover, m.cover)
	}
	p := filepath.Join(t.TempDir(), "attachment.bin")
	if err := os.WriteFile(p, data, 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	pic := cover(t)
	with, err := m.fileData(f, Patch{ChangeCover: true, Cover: pic})
	if err != nil || !bytes.HasPrefix(with, data) {
		t.Fatal(err)
	}
	slot.end = int64(len(with))
	if err = m.readCover(bytes.NewReader(with), slot, &r, true); err != nil || m.cover != 3 || !bytes.Equal(pic, r.Cover) {
		t.Fatal(err, m.cover)
	}
}
