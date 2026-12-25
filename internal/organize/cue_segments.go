package organize

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"meikotag/internal/match"
	"meikotag/internal/media"
)

// A CUE FILE entry is a display hint. The caller supplies the explicitly
// selected audio, never a path from the sheet.
type CueSheet struct {
	File   string
	Starts []int
	Tracks []Track
}

func IsCueSheet(text string) bool {
	return isCue(strings.Split(strings.TrimPrefix(text, "\ufeff"), "\n"))
}

func ParseCueSheet(text string) (CueSheet, error) {
	var sheet CueSheet
	if len(text) > 4<<20 {
		return sheet, errors.New("CUE 超过 4 MiB")
	}
	lines := strings.Split(strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r", ""), "\n")
	expected := 0
	for n, line := range lines {
		key, rest := cueToken(line)
		switch key {
		case "FILE":
			if sheet.File != "" || expected > 0 {
				return CueSheet{}, errors.New("分轨导出仅适用于单个 FILE 的整轨 CUE。多文件可使用粘贴曲目表")
			}
			sheet.File = rest
		case "TRACK":
			num, kind := cueToken(rest)
			i, e := strconv.Atoi(num)
			if sheet.File == "" || e != nil || i != expected+1 || expected >= 99 || !strings.EqualFold(kind, "AUDIO") {
				return CueSheet{}, fmt.Errorf("第 %d 行不是从 01 连续编号的音频轨", n+1)
			}
			expected++
		case "INDEX":
			id, ts := cueToken(rest)
			if id != "01" {
				continue
			}
			ms, ok := cueTime(ts)
			frame := int((ms*75 + 500) / 1000)
			if !ok || len(sheet.Starts) != expected-1 || frame > 999*60*75 || len(sheet.Starts) > 0 && frame <= sheet.Starts[len(sheet.Starts)-1] {
				return CueSheet{}, fmt.Errorf("第 %d 行 INDEX 01 缺失、重复或时间倒序", n+1)
			}
			sheet.Starts = append(sheet.Starts, frame)
		}
	}
	if expected == 0 || len(sheet.Starts) != expected {
		return CueSheet{}, errors.New("每条音轨都需要唯一的 INDEX 01")
	}
	rows, e := cueTrackTable(lines, true)
	if e != nil {
		return CueSheet{}, e
	}
	for i := range rows {
		rows[i].Tags["TRACKTOTAL"] = []string{strconv.Itoa(expected)}
	}
	sheet.Tracks = rows
	return sheet, nil
}
func (s CueSheet) TOC(millis int64) (match.TOC, error) {
	out := match.TOC{LeadOut: int((millis*75+500)/1000) + 150}
	for _, f := range s.Starts {
		out.Starts = append(out.Starts, 150+f)
	}
	return out, out.Validate()
}
func (s CueSheet) StartMS(i int) int64 { return (int64(s.Starts[i])*1000 + 37) / 75 }
func (s CueSheet) SplitFiles(hidden bool) ([]media.SplitFile, error) {
	if len(s.Starts) != len(s.Tracks) || len(s.Tracks) == 0 {
		return nil, errors.New("未载入有效的分轨信息")
	}
	var out []media.SplitFile
	if hidden && s.Starts[0] > 0 {
		t := media.Tags{"TRACKNUMBER": {"0"}, "TITLE": {"前置音频"}}
		// Share the album context only. Track identifiers, performers and
		// ISRCs of track 01 do not identify the hidden audio.
		for _, k := range []string{"ALBUM", "ALBUMARTIST", "ALBUMARTISTS", "DATE", "DISCNUMBER", "DISCTOTAL", "MUSICBRAINZ_ALBUMID", "MUSICBRAINZ_ALBUMARTISTID", "MUSICBRAINZ_RELEASEGROUPID", "MUSICBRAINZ_DISCID", "DISCOGS_RELEASE_ID"} {
			if values := s.Tracks[0].Tags[k]; len(values) > 0 {
				t[k] = append([]string(nil), values...)
			}
		}
		out = append(out, media.SplitFile{Filename: "00 - 前置音频.flac", Tags: t})
	}
	for i, v := range s.Tracks {
		name := strings.TrimRight(strings.TrimSpace(unsafeName.ReplaceAllString(v.Tags.First("TITLE"), "_")), " .")
		if name == "" {
			return nil, fmt.Errorf("请补全第 %d 轨曲名", i+1)
		}
		dest := fmt.Sprintf("%02d - %s.flac", i+1, name)
		if !filepath.IsLocal(dest) || filepath.Base(dest) != dest {
			return nil, errors.New("曲名无法生成安全的文件名")
		}
		out = append(out, media.SplitFile{Filename: dest, Frame: int64(s.Starts[i]), Tags: v.Tags.Copy()})
	}
	for i := range out {
		out[i].Tags["TRACKTOTAL"] = []string{strconv.Itoa(len(out))}
	}
	return out, nil
}
