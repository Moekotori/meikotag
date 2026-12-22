package lyrics

import "testing"

func TestTTMLLinkedTranslations(t *testing.T) {
	raw := `<tt xmlns:itunes="http://itunes.apple.com/lyric-ttml-extensions" xmlns:ttm="http://www.w3.org/ns/ttml#metadata">
	<head><metadata><iTunesMetadata xmlns="http://music.apple.com/lyric-ttml-internal">
	<translations>
	<translation xml:lang="en"><text for="L2">rain</text><text for="L1">sky</text></translation>
	<translation xml:lang="zh-Hans-CN"><text for="L1">天<br/>空</text></translation>
	</translations>
	<transliterations>
	<transliteration xml:lang="ja-Latn"><text for="L1"><span>so</span><span>ra</span></text></transliteration>
	<transliteration xml:lang="ja-Hira"><text for="L1">そら</text></transliteration>
	</transliterations></iTunesMetadata></metadata></head>
	<body><div><p begin="1s" end="2s" itunes:key="L1">空</p><p begin="3s" end="4s" itunes:key="L2">雨<span ttm:role="x-translation">小雨</span></p></div></body>
	</tt>`
	for _, target := range []string{"原文", EchoJSON, "TTML", "Lyrics JSON", "Lyrics YAML"} {
		doc, e := Convert(raw, target)
		c, _, err := readRows(doc)
		if e != nil || err != nil || len(c) != 2 || c[0].Text != "空" || c[0].Translation != "天\n空" || c[0].Roman != "sora" || c[0].Kana != "そら" || c[1].Translation != "小雨" {
			t.Fatal(target, e, err, c, doc)
		}
	}
}
