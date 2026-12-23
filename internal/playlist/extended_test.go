package playlist

import (
	"path/filepath"
	"strings"
	"testing"

	textcodec "meikotag/internal/charset"
)

func TestStatefulPlaylistBOM(t *testing.T) {
	for _, name := range []string{"UTF-7", "SCSU", "BOCU-1"} {
		c := textcodec.Codec(name)
		if c == nil {
			continue
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			s, err := c.NewEncoder().String("\ufeff夜空.flac\r\n")
			if err != nil {
				t.Fatal(err)
			}
			raw := []byte(s)
			doc, f, e := textcodec.Decode(raw, "", 200)
			if e != nil || string(doc) != "夜空.flac\r\n" || f.Name != name || !f.JoinedBOM(raw) {
				t.Fatal(doc, f, e)
			}
			got, hits, e := Rewrite(t.Context(), filepath.Join(root, "test.m3u"), raw, func(p string) (string, int64) {
				if p == filepath.Join(root, "夜空.flac") {
					return "新曲.flac", 42
				}
				return "", 0
			})
			expected, e2 := c.NewEncoder().String("\ufeff新曲.flac\r\n")
			if e != nil || e2 != nil || hits[42] != 1 || string(got) != expected {
				t.Fatalf("%v %v %v %x != %x", e, e2, hits, got, expected)
			}
		})
	}
}

func TestExtendedLists(t *testing.T) {
	dir := t.TempDir()
	lookup := func(path string) (string, int64) {
		if path == filepath.Join(dir, "a song.flac") {
			return "new & song.flac", 73
		}
		return "", 0
	}
	for _, tc := range []struct{ ext, body, old, replacement string }{
		{"ram", "# comment\r\na song.flac\r\nhttps://example.org/a song.flac", "a song.flac", "new & song.flac"},
		{"wax", "[Reference]\r\nRef1=a song.flac\r\nTitle1=a song.flac", "a song.flac", "new & song.flac"},
		{"wvx", "<ASX><ENTRY><REF HREF='a song.flac'/></ENTRY></ASX>", "a song.flac", "new &amp; song.flac"},
		{"wmx", "<ASX><ENTRYREF HREF='a song.flac'/></ASX>", "a song.flac", "new &amp; song.flac"},
		{"sml", "<smil><audio src='a song.flac'/></smil>", "a song.flac", "new &amp; song.flac"},
		{"smil", "<smil><body><seq><ref src='a song.flac'/><img src='a song.flac'/></seq></body></smil>", "a song.flac", "new &amp; song.flac"},
		{"b4s", "<WinampXML><playlist><entry Playstring='file:a%20song.flac'><Name>a song.flac</Name></entry></playlist></WinampXML>", "a%20song.flac", "new%20&amp;%20song.flac"},
		{"jspf", `{ "playlist":{"title":"a song.flac","track":[ {"location": [ "https://invalid/a", "a%20song.flac?t=4" ],"extension":{"location":"a%20song.flac"}} ] } }`, "a%20song.flac", "new%20&%20song.flac"},
		{"jspf", `{"playlist":{"track":[{"location":"a\u0020song.flac"}]}}`, `a\u0020song.flac`, "new%20&%20song.flac"},
	} {
		path := filepath.Join(dir, "set."+tc.ext)
		want := strings.Replace(tc.body, tc.old, tc.replacement, 1)
		got, counts, e := Rewrite(t.Context(), path, []byte(tc.body), lookup)
		if e != nil || !Supported(path) || counts[73] != 1 || string(got) != want {
			t.Errorf("%s %v %v %s", tc.ext, e, counts, got)
		}
	}
	for _, bad := range []string{
		`{"playlist":{"track":[{"location":["a song.flac"]}]}}{}`,
		`{"playlist":{"track":[{"location":["a song.flac"],"location":[]} ]}}`,
		`{"playlist":{"track":[{"location":["a song.flac"]}`,
		`{"playlist":{"track":[{"location":[3]}]}}`,
	} {
		if got, _, e := Rewrite(t.Context(), filepath.Join(dir, "set.jspf"), []byte(bad), lookup); e == nil || got != nil {
			t.Errorf("bad list %v %s", e, got)
		}
	}
}
