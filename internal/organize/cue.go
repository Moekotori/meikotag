package organize

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"meikotag/internal/media"
)

func cueToken(line string) (string, string) {
	line = strings.TrimSpace(line)
	at := strings.IndexAny(line, " \t")
	if at < 0 {
		return strings.ToUpper(line), ""
	}
	return strings.ToUpper(line[:at]), strings.TrimSpace(line[at:])
}

func cueValue(value string) (string, error) {
	if strings.HasPrefix(value, "\"") {
		if len(value) < 2 || value[len(value)-1] != '"' {
			return "", errors.New("CUE 字段引号不完整")
		}
		value = strings.ReplaceAll(value[1:len(value)-1], "\"\"", "\"")
	}
	return strings.TrimSpace(value), nil
}

// A FILE plus TRACK declaration distinguishes a CUE sheet from a numbered
// clipboard list. FILE is a time-base boundary, never a path to open.
func isCue(lines []string) bool {
	file := false
	for _, line := range lines {
		switch k, _ := cueToken(line); k {
		case "FILE":
			file = true
		case "TRACK":
			if file {
				return true
			}
		}
	}
	return false
}

func cueTracks(lines []string) ([]Track, error) {
	return cueTrackTable(lines, false)
}
func cueTrackTable(lines []string, allowUntitled bool) ([]Track, error) {
	common := media.Tags{}
	var tracks []Track
	var current media.Tags
	global := true
	previous := -1
	var start int64
	for n, line := range lines {
		if len(line) > 8192 {
			return nil, fmt.Errorf("CUE 第 %d 行过长", n+1)
		}
		key, raw := cueToken(line)
		switch key {
		case "FILE":
			previous = -1
			continue
		case "TRACK":
			global = false
			num, kind := cueToken(raw)
			current = nil
			if !strings.EqualFold(kind, "AUDIO") {
				previous = -1
				continue
			}
			i, e := strconv.ParseUint(num, 10, 16)
			if e != nil || i == 0 || len(tracks) >= 2000 {
				return nil, fmt.Errorf("CUE 第 %d 行音轨编号或总数异常", n+1)
			}
			current = common.Copy()
			current["TRACKNUMBER"] = []string{strconv.Itoa(int(i))}
			tracks = append(tracks, Track{Tags: current})
			continue
		case "INDEX":
			if current == nil {
				continue
			}
			index, at := cueToken(raw)
			if index != "01" {
				continue
			}
			ms, ok := cueTime(at)
			if !ok {
				return nil, fmt.Errorf("CUE 第 %d 行时间无效", n+1)
			}
			if previous >= 0 {
				if previous == len(tracks)-1 || start >= ms {
					return nil, errors.New("CUE 音轨起点重复或倒序")
				}
				tracks[previous].Millis = ms - start
			}
			previous, start = len(tracks)-1, ms
			continue
		case "REM":
			key, raw = cueToken(raw)
			switch key {
			case "DATE", "GENRE", "DISCNUMBER", "DISCTOTAL":
			default:
				continue
			}
		case "PERFORMER":
			key = "ARTIST"
		case "TITLE":
			if global {
				key = "ALBUM"
			}
		case "SONGWRITER":
			key = "LYRICIST"
		case "ISRC":
		case "CATALOG":
			key = "CATALOGNUMBER"
		default:
			continue
		}
		v, e := cueValue(raw)
		if e != nil {
			return nil, e
		}
		if v == "" {
			continue
		}
		if global {
			common[key] = []string{v}
			if key == "ARTIST" {
				common["ALBUMARTIST"] = []string{v}
			}
		} else if current != nil {
			current[key] = []string{v}
		}
	}
	if len(tracks) == 0 {
		return nil, errors.New("CUE 中没有音频轨道")
	}
	for _, track := range tracks {
		if track.Tags.First("TITLE") == "" {
			if allowUntitled {
				continue
			}
			return nil, fmt.Errorf("CUE 第 %s 轨缺少曲名，请补全后预览", track.Tags.First("TRACKNUMBER"))
		}
	}
	return tracks, nil
}

func cueTime(v string) (int64, bool) {
	m, tail, ok := strings.Cut(v, ":")
	if !ok {
		return 0, false
	}
	s, f, ok := strings.Cut(tail, ":")
	minutes, e1 := strconv.ParseUint(m, 10, 20)
	seconds, e2 := strconv.ParseUint(s, 10, 8)
	frames, e3 := strconv.ParseUint(f, 10, 8)
	if !ok || e1 != nil || e2 != nil || e3 != nil || seconds >= 60 || frames >= 75 {
		return 0, false
	}
	return int64((minutes*60+seconds)*1000 + (frames*1000+37)/75), true
}
