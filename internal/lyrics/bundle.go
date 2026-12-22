package lyrics

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const bundleJSON = "多轨 JSON"

func bundleKey(k string) bool {
	switch k {
	case "lrc", "yrc", "tlyric", "romalrc", "ytlrc", "yromalrc":
		return true
	}
	return false
}

// Only the supported plain lyric payloads may be embedded. Never recurse
// through a nested provider response or arbitrary JSON strings.
func simpleTimed(src string) bool {
	switch Detect(src) {
	case "LRC", "增强 LRC", "TRC", "SPL", "LYS", "YRC", "KRC", "QRC":
		return true
	}
	return false
}

func bundleRows(raw string) ([]Cue, error) {
	var fields rawObject
	if len(raw) > MaxBytes || json.Unmarshal([]byte(raw), &fields) != nil {
		return nil, errors.New("多轨歌词 JSON 格式异常")
	}
	track := func(names ...string) string {
		for _, name := range names {
			var src string
			if name == "syncedLyrics" {
				_ = json.Unmarshal(fields[name], &src)
			} else {
				var field struct{ Lyric string }
				if json.Unmarshal(fields[name], &field) == nil {
					src = field.Lyric
				}
			}
			if strings.TrimSpace(src) != "" {
				return strings.ReplaceAll(src, "\r\n", "\n")
			}
		}
		return ""
	}
	main, words := track("lrc", "syncedLyrics"), track("yrc")
	if !simpleTimed(main) {
		main, words = words, ""
	}
	if !simpleTimed(main) {
		return nil, errors.New("没有可读取的同步歌词字段")
	}
	s, err := OpenSheet(map[string][]string{Main: {main}}, 0, Main)
	if err != nil {
		return nil, err
	}
	for _, v := range [][3]string{{Trans, "翻译", track("tlyric", "ytlrc")}, {Roman, "罗马音", track("romalrc", "yromalrc")}, {Word, "逐字", words}} {
		if v[2] == "" {
			continue
		}
		if !simpleTimed(v[2]) && Detect(v[2]) != "纯文本" {
			return nil, fmt.Errorf("%s的内层歌词格式无法识别", v[1])
		}
		if err = s.Attach(v[0], v[2], false); err != nil {
			// Some row clocks are rounded to centiseconds. Attach by index
			// only if every word row has matching text and the same count.
			if v[0] == Word {
				rows, _, e := readRows(v[2])
				if e == nil && len(rows) == len(s.Cues) && s.Attach(Word, v[2], true) == nil {
					continue
				}
			}
			return nil, fmt.Errorf("多轨歌词中的%s未对齐 · %w", v[1], err)
		}
	}
	return s.Cues, nil
}
