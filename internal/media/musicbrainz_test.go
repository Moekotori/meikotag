package media

import (
	"bytes"
	"os"
	"slices"
	"testing"

	"go.senan.xyz/taglib"
)

func TestNativeMusicBrainz(t *testing.T) {
	const old = "11111111-1111-4111-8111-111111111111"
	const next = "22222222-2222-4222-8222-222222222222"
	for _, v := range []byte{3, 4} {
		t.Run(string('0'+v), func(t *testing.T) {
			frame := func(key, content string) []byte {
				h := append([]byte(key), syncBytes(len(content))...)
				return append(append(h, 0, 0), content...)
			}
			other := frame("UFID", "https://example.test\x00\x81\x02")
			body := slices.Concat(other, frame("UFID", mbOwner+old), frame("TXXX", "\x00MusicBrainz Album Id\x00"+old), frame("TXXX", "\x00MUSICBRAINZ_TRACKID\x00"+next), frame("TXXX", "\x00MUSICBRAINZ_ALBUMID\x00"+old))
			head := append([]byte{'I', 'D', '3', v, 0, 0}, syncBytes(len(body))...)
			audio := mp3Fixture(8000)
			path := fixture(t, "mp3", slices.Concat(head, body, audio))
			r, e := Read(path)
			if e != nil || !r.nativeMP3 || !r.Tags.ConflictingID("MUSICBRAINZ_TRACKID") || !slices.Equal(r.Tags["MUSICBRAINZ_ALBUMID"], []string{old}) {
				t.Fatal(e, r.Tags)
			}
			r, _, e = Save(t.Context(), r, Patch{Tags: Tags{"TITLE": {"Example"}}}, true)
			if e != nil {
				t.Fatal(e)
			}
			saved, e := os.ReadFile(path)
			if e != nil || !bytes.Contains(saved, body) {
				t.Fatal("unrelated edit touched original frames", e)
			}
			r, receipt, e := Save(t.Context(), r, Patch{Tags: Tags{"MUSICBRAINZ_TRACKID": {next}, "MUSICBRAINZ_ALBUMID": {next}}}, true)
			if e != nil || r.Tags.HasIDConflict() {
				t.Fatal(e, r.Tags)
			}
			check, e := taglib.ReadTags(path)
			if e != nil || !slices.Equal(check["MUSICBRAINZ_TRACKID"], []string{next}) || !slices.Equal(check["MUSICBRAINZ_ALBUMID"], []string{next}) {
				t.Fatal(e, check)
			}
			b, e := os.ReadFile(path)
			if e != nil || !bytes.Contains(b, other) || !bytes.Contains(b, []byte(mbOwner+next)) || bytes.Contains(b, []byte(old)) || !bytes.HasSuffix(b, audio) {
				t.Fatal("raw frame or payload mismatch", e)
			}
			restored, e := os.ReadFile(receipt.Backup)
			if e != nil || !bytes.Equal(restored, saved) {
				t.Fatal("backup mismatch", e)
			}
			r, _, e = Save(t.Context(), r, Patch{Tags: Tags{"MUSICBRAINZ_TRACKID": nil}}, true)
			if e != nil || r.Tags.First("MUSICBRAINZ_TRACKID") != "" {
				t.Fatal(e, r.Tags)
			}
			b, _ = os.ReadFile(path)
			if !bytes.Contains(b, other) || bytes.Contains(b, []byte(mbOwner)) {
				t.Fatal("wrong UFID was removed")
			}
		})
	}
}
