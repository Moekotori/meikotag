package playlist

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/unicode"
)

func TestRewriteLocalReferences(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "Music", "old name.flac")
	abs := filepath.ToSlash(old)
	u := "file:///" + strings.ReplaceAll(strings.TrimPrefix(abs, "/"), " ", "%20")
	lookup := func(path string) (string, int64) {
		switch path {
		case old:
			return "新 & 名.flac", 17
		case filepath.Join(root, "Music", "old name.lrc"):
			return "新 & 名.lrc", 17
		}
		return "", 0
	}
	cases := []struct {
		ext, before, after string
		count              int
	}{
		{".m3u8", "\ufeff#EXTM3U\r\n#EXTINF:20,old name.flac\r\n  ../Music/old name.flac  \r\n../Music/old name.lrc\r\nhttps://example.org/Music/old name.flac\r\n../Another/old name.flac",
			"\ufeff#EXTM3U\r\n#EXTINF:20,old name.flac\r\n  ../Music/新 & 名.flac  \r\n../Music/新 & 名.lrc\r\nhttps://example.org/Music/old name.flac\r\n../Another/old name.flac", 2},
		{".M3U", "\"..\\Music\\old name.flac\"\n" + abs + "\n" + u + "#t=4\r\n../Music/old name.flac.tmp\n", "\"..\\Music\\新 & 名.flac\"\n" + strings.TrimSuffix(abs, "old name.flac") + "新 & 名.flac\n" + strings.TrimSuffix(u, "old%20name.flac") + "%E6%96%B0%20&%20%E5%90%8D.flac#t=4\r\n../Music/old name.flac.tmp\n", 3},
		{".pls", "[playlist]\r\nFiLe1 = '../Music/old name.flac'\r\nTitle1=../Music/old name.flac\r\nLength1=82\r\n", "[playlist]\r\nFiLe1 = '../Music/新 & 名.flac'\r\nTitle1=../Music/old name.flac\r\nLength1=82\r\n", 1},
		{".wpl", "<?wpl version=\"1.0\"?><smil><body><seq><media name='old name.flac' src=\"..\\Music\\old name.flac\"/></seq></body></smil>", "<?wpl version=\"1.0\"?><smil><body><seq><media name='old name.flac' src=\"..\\Music\\新 &amp; 名.flac\"/></seq></body></smil>", 1},
		{".zpl", "<smil><media src='../Music/old name.flac' albumTitle='old name.flac' /></smil>", "<smil><media src='../Music/新 &amp; 名.flac' albumTitle='old name.flac' /></smil>", 1},
		{".asx", "<ASX><ENTRY><REF HREF='../Music/old name.flac'/></ENTRY></ASX>", "<ASX><ENTRY><REF HREF='../Music/新 &amp; 名.flac'/></ENTRY></ASX>", 1},
		{".xspf", "<playlist><trackList><track><location>../Music/old%20name.flac</location><title>old name.flac</title></track></trackList></playlist>", "<playlist><trackList><track><location>../Music/%E6%96%B0%20&amp;%20%E5%90%8D.flac</location><title>old name.flac</title></track></trackList></playlist>", 1},
		{".xspf", "<track><location><![CDATA[../Music/old%20name.flac]]></location></track>", "<track><location><![CDATA[../Music/%E6%96%B0%20&%20%E5%90%8D.flac]]></location></track>", 1},
	}
	for _, tc := range cases {
		got, hits, err := Rewrite(t.Context(), filepath.Join(root, "Lists", "abc"+tc.ext), []byte(tc.before), lookup)
		if err != nil || string(got) != tc.after || hits[17] != tc.count {
			t.Errorf("%s: %v %v\n got %q\nwant %q", tc.ext, err, hits, got, tc.after)
		}
	}
}

func TestPlaylistEncodingAndOpaqueFields(t *testing.T) {
	root := t.TempDir()
	lookup := func(path string) (string, int64) {
		if path == filepath.Join(root, "旧歌.mp3") {
			return "#海浪.mp3", 1
		}
		return "", 0
	}
	before, after := "#EXTM3U\r\n旧歌.mp3\r\n#旧歌.mp3\n其他目录/旧歌.mp3", "#EXTM3U\r\n./#海浪.mp3\r\n#旧歌.mp3\n其他目录/旧歌.mp3"
	for _, c := range []charset{{}, {bom: []byte{239, 187, 191}}, {codec: simplifiedchinese.GB18030}, {bom: []byte{255, 254}, codec: unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM)}, {bom: []byte{254, 255}, codec: unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM)}} {
		input, _ := c.encode([]byte(before))
		expect, _ := c.encode([]byte(after))
		output, hits, err := Rewrite(t.Context(), filepath.Join(root, "听歌.m3u"), input, lookup)
		if err != nil || !bytes.Equal(output, expect) || hits[1] != 1 {
			t.Fatalf("%v %v %v", c, hits, err)
		}
	}
	if _, _, e := Rewrite(t.Context(), filepath.Join(root, "bad.m3u"), []byte("abc\x00binary"), lookup); e == nil {
		t.Fatal("accepted binary data")
	}
}
