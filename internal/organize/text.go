// Package organize prepares changes for review. Parsing and pairing never
// read or modify the selected files.
package organize

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
	"meikotag/internal/lazyregexp"
	"meikotag/internal/media"
)

type Track struct {
	Tags   media.Tags
	Millis int64
}

var aliases = map[string]string{
	"title": "TITLE", "song": "TITLE", "曲名": "TITLE", "标题": "TITLE", "歌名": "TITLE", "曲目": "TITLE", "曲タイトル": "TITLE",
	"artist": "ARTIST", "artists": "ARTIST", "vocal": "ARTIST", "vocals": "ARTIST", "vo": "ARTIST", "演唱": "ARTIST", "歌唱": "ARTIST", "歌": "ARTIST", "艺术家": "ARTIST", "歌手": "ARTIST", "アーティスト": "ARTIST",
	"track": "TRACKNUMBER", "tr": "TRACKNUMBER", "no": "TRACKNUMBER", "编号": "TRACKNUMBER", "序号": "TRACKNUMBER", "音轨": "TRACKNUMBER", "音轨号": "TRACKNUMBER",
	"disc": "DISCNUMBER", "cd": "DISCNUMBER", "碟号": "DISCNUMBER", "碟": "DISCNUMBER",
	"album": "ALBUM", "专辑": "ALBUM", "アルバム": "ALBUM",
	"albumartist": "ALBUMARTIST", "专辑艺术家": "ALBUMARTIST",
	"date": "DATE", "year": "DATE", "年份": "DATE", "发行日期": "DATE",
	"原曲": "ORIGINALTITLE", "original": "ORIGINALTITLE", "originaltitle": "ORIGINALTITLE",
	"circle": "LABEL", "label": "LABEL", "社团": "LABEL", "サークル": "LABEL", "厂牌": "LABEL",
	"music": "COMPOSER", "composer": "COMPOSER", "作曲": "COMPOSER",
	"arr": "ARRANGER", "arrange": "ARRANGER", "arranger": "ARRANGER", "编曲": "ARRANGER", "編曲": "ARRANGER", "アレンジ": "ARRANGER",
	"lyrics": "LYRICIST", "lyricist": "LYRICIST", "作词": "LYRICIST", "作詞": "LYRICIST",
	"mix": "MIXER", "mixer": "MIXER", "mixing": "MIXER", "混音": "MIXER",
	"duration": "TIME", "time": "TIME", "length": "TIME", "时长": "TIME", "時間": "TIME",
	"genre": "GENRE", "流派": "GENRE", "isrc": "ISRC",
}

func compact(v string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, norm.NFKC.String(v))
}
func field(v string) string {
	if strings.TrimSpace(v) == "#" {
		return "TRACKNUMBER"
	}
	k := compact(v)
	if k == "tracknumber" || k == "discnumber" {
		return strings.ToUpper(k)
	}
	return aliases[k]
}

var (
	discLine  = lazyregexp.New("(?i)^\\s*(?:cd|disc|disk|碟)\\s*[-.:：#]?\\s*([0-9]{1,3})(?:$|\\s+.*$)")
	numbered  = lazyregexp.New("(?i)^(?:tr(?:ack)?\\.?\\s*)?([0-9]{1,3})(?:[.．、:：)）_-]\\s*|\\s+|$)(.*)$")
	dash      = lazyregexp.New("\\s+[-–—－]\\s+")
	spaceCols = lazyregexp.New("[ \\x{00a0}　]{2,}")
	clockTail = lazyregexp.New("(?:^|[\\s　]+|[（(\\[])(?:([0-9]{1,2})[:：])?([0-9]{1,3})[:：]([0-5][0-9])[）)\\]]?$")
	tableRule = lazyregexp.New("^[-: |\\t]+$")
)

func duration(s string) (string, int64) {
	s = strings.TrimSpace(s)
	m := clockTail.FindStringSubmatch(s)
	if m == nil {
		return s, 0
	}
	h, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	sec, _ := strconv.Atoi(m[3])
	if h > 0 && min >= 60 {
		return s, 0
	}
	return strings.TrimSpace(strings.TrimSuffix(s, m[0])), int64((h*60+min)*60+sec) * 1000
}

func number(v string) string {
	a, _, _ := strings.Cut(strings.TrimSpace(v), "/")
	a = strings.TrimSpace(strings.TrimRight(a, ".．、)）"))
	n, err := strconv.ParseUint(a, 10, 20)
	if err != nil {
		return ""
	}
	return strconv.Itoa(int(n))
}
func put(t *Track, k, v string) {
	v = strings.TrimSpace(v)
	if k == "" || v == "" {
		return
	}
	switch k {
	case "TIME":
		_, t.Millis = duration(v)
		return
	case "TRACKNUMBER", "DISCNUMBER":
		v = number(v)
	case "TITLE", "ARTIST":
		if text, ms := duration(v); ms > 0 && text != "" {
			v = text
			t.Millis = ms
		}
	}
	if v != "" {
		t.Tags[k] = []string{v}
	}
}

// Parse handles clipboard tables and numbered, optionally multiline credits.
// Preserve repeated titles and numbers: duplicates must be resolved in review.
func Parse(text string) ([]Track, error) {
	if len(text) > 1<<20 || !utf8.ValidString(text) || strings.ContainsAny(text, "\x00\v") {
		return nil, errors.New("请粘贴 1 MiB 以内的有效曲目文字")
	}
	text = strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	if rows, ok, e := delimited(text); ok {
		return rows, e
	}
	var lines []string
	for _, raw := range strings.Split(text, "\n") {
		line := strings.Trim(strings.TrimSuffix(strings.TrimSpace(raw), "\\"), " 　")
		if line != "" && !tableRule.MatchString(line) && !strings.HasPrefix(line, "~~~") && !strings.HasPrefix(line, "```") {
			lines = append(lines, line)
		}
	}
	if isCue(lines) {
		return cueTracks(lines)
	}
	var tracks []Track
	common := Track{Tags: media.Tags{}}
	var header []string
	var current *Track
	var pending string
	for i, line := range lines {
		if len(line) > 8192 {
			return nil, fmt.Errorf("第 %d 行过长", i+1)
		}
		if len(tracks) > 2000 {
			return nil, errors.New("单份曲目表最多 2,000 首")
		}
		if d := discLine.FindStringSubmatch(line); d != nil {
			put(&common, "DISCNUMBER", d[1])
			current = nil
			pending = ""
			continue
		}
		if at := strings.IndexAny(line, ":："); at > 0 {
			if k := field(line[:at]); k != "" {
				target := current
				if target == nil || k == "ALBUM" || k == "ALBUMARTIST" || k == "LABEL" || k == "DISCNUMBER" || k == "DATE" {
					target = &common
				}
				_, n := utf8.DecodeRuneInString(line[at:])
				put(target, k, line[at+n:])
				continue
			}
		}
		if title, ms := duration(line); ms > 0 && title == "" && current != nil && pending == "" {
			current.Millis = ms
			continue
		}
		t := Track{Tags: common.Tags.Copy()}
		var cols []string
		switch {
		case strings.Contains(line, "\t"):
			cols = strings.Split(line, "\t")
		case strings.Count(line, "|") >= 2:
			cols = strings.Split(strings.TrimSuffix(strings.TrimPrefix(line, "|"), "|"), "|")
		}
		if len(cols) > 1 {
			if pending != "" && len(header) == 0 && number(cols[0]) == "" {
				cols = append([]string{pending}, cols...)
			}
			keys := make([]string, len(cols))
			hasTitle := false
			recognized := 0
			for j, c := range cols {
				keys[j] = field(c)
				hasTitle = hasTitle || keys[j] == "TITLE"
				if keys[j] != "" {
					recognized++
				}
			}
			if hasTitle && recognized >= 2 && number(cols[0]) == "" {
				header = keys
				continue
			}
			if len(header) > 0 {
				for j, c := range cols {
					if j < len(header) {
						put(&t, header[j], c)
					}
				}
			} else {
				if number(cols[0]) == "" {
					continue
				}
				put(&t, "TRACKNUMBER", cols[0])
				for _, c := range cols[1:] {
					if s, ms := duration(c); s == "" && ms > 0 {
						t.Millis = ms
						continue
					}
					if t.Tags.First("TITLE") == "" {
						if parts := dash.Split(c, 2); len(parts) == 2 && len(cols) == 3 && clockTail.MatchString(strings.TrimSpace(cols[2])) {
							put(&t, "ARTIST", parts[0])
							put(&t, "TITLE", parts[1])
						} else {
							put(&t, "TITLE", c)
						}
					} else if t.Tags.First("ARTIST") == "" {
						put(&t, "ARTIST", c)
					}
				}
			}
		} else {
			m := numbered.FindStringSubmatch(line)
			song := line
			if m != nil {
				pending = m[1]
				song = strings.TrimSpace(m[2])
				if song == "" {
					continue
				}
			} else if pending == "" {
				if i == 0 && len(lines) > 1 && (discLine.MatchString(lines[1]) || numbered.MatchString(lines[1])) && compact(line) != "tracklist" {
					put(&common, "ALBUM", line)
				}
				continue
			}
			put(&t, "TRACKNUMBER", pending)
			song, t.Millis = duration(song)
			parts := dash.Split(song, 2)
			switch {
			case len(parts) == 2:
				put(&t, "ARTIST", parts[0])
				put(&t, "TITLE", parts[1])
			case spaceCols.MatchString(song):
				pieces := spaceCols.Split(song, 2)
				put(&t, "TITLE", pieces[0])
				put(&t, "ARTIST", pieces[1])
			default:
				put(&t, "TITLE", song)
			}
		}
		pending = ""
		if t.Tags.First("TITLE") == "" {
			continue
		}
		tracks = append(tracks, t)
		current = &tracks[len(tracks)-1]
	}
	if len(tracks) == 0 {
		return nil, errors.New("没有识别出曲目，请检查编号或表头")
	}
	if len(tracks) > 2000 {
		return nil, errors.New("单份曲目表最多 2,000 首")
	}
	return tracks, nil
}
