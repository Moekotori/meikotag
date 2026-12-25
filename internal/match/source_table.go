package match

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// SourceTable accepts an exported catalog when a public list is unavailable.
// Only validated platform identifiers are used for subsequent requests.
func SourceTable(source, text string, playlist bool) (SourceList, error) {
	out := SourceList{Source: source, Playlist: playlist}
	if (source != NetEase && source != QQ) || len(text) > 4<<20 {
		return out, errors.New("来源无效或曲目表超过 4 MiB")
	}
	text = strings.TrimPrefix(text, "\ufeff")
	header, _, _ := strings.Cut(text, "\n")
	r := csv.NewReader(strings.NewReader(text))
	r.ReuseRecord = true
	if strings.Contains(header, "\t") {
		r.Comma = '\t'
	}
	first, e := r.Read()
	if e != nil || len(first) > 64 {
		return out, errors.New("请在曲目表首行填写列名，最多 64 列")
	}
	fields := map[string]int{}
	for i, v := range first {
		k := strings.ToUpper(strings.TrimSpace(v))
		switch k {
		case "曲名", "歌曲名", "NAME":
			k = "TITLE"
		case "艺术家", "艺人", "歌手":
			k = "ARTIST"
		case "专辑", "专辑名":
			k = "ALBUM"
		case "歌曲编号", "歌曲ID", "SONGID":
			k = "ID"
		case "SONGMID":
			k = "MID"
		case "时长毫秒", "毫秒":
			k = "MS"
		case "音轨号", "轨号", "TRACKNUMBER":
			k = "TRACK"
		case "TITLE", "ARTIST", "ALBUM", "ID", "MID", "MS", "TRACK":
		default:
			continue
		}
		if _, ok := fields[k]; ok {
			return out, fmt.Errorf("曲目表列名重复 · %s", k)
		}
		fields[k] = i
	}
	primary := "ID"
	if source == QQ {
		primary = "MID"
	}
	if _, ok := fields[primary]; !ok {
		return out, fmt.Errorf("%s 曲目表需要 %s 列", source, primary)
	}
	if _, ok := fields["TITLE"]; !ok {
		return out, errors.New("曲目表需要 TITLE 或曲名列")
	}
	for n := 2; ; n++ {
		row, e := r.Read()
		if e == io.EOF {
			break
		}
		if e != nil {
			return out, fmt.Errorf("曲目表第 %d 条记录的列数或引号无效", n)
		}
		if len(out.Tracks) >= 2000 {
			return out, errors.New("曲目表超过 2,000 首，请分批导入")
		}
		get := func(k string) string {
			if i, ok := fields[k]; ok {
				return strings.TrimSpace(row[i])
			}
			return ""
		}
		numeric, id := get("ID"), get(primary)
		if numeric != "" {
			v, e := strconv.ParseUint(numeric, 10, 63)
			if e != nil || v == 0 {
				return out, fmt.Errorf("第 %d 条记录的歌曲 ID 无效", n)
			}
			numeric = strconv.FormatUint(v, 10)
			if source == NetEase {
				id = numeric
			}
		}
		if !songID.MatchString(id) || id == "0" || get("TITLE") == "" || len(get("TITLE"))+len(get("ALBUM"))+len(get("ARTIST")) > 8192 {
			return out, fmt.Errorf("第 %d 条记录的歌曲编号或名称无效", n)
		}
		var ms int64
		var track int
		if v := get("MS"); v != "" {
			ms, e = strconv.ParseInt(v, 10, 48)
			if e != nil || ms < 0 {
				return out, fmt.Errorf("第 %d 条记录的时长应为毫秒数", n)
			}
		}
		if v := get("TRACK"); v != "" && !playlist {
			track, e = strconv.Atoi(v)
			if e != nil || track < 0 || track > 65535 {
				return out, fmt.Errorf("第 %d 条记录的轨号无效", n)
			}
		}
		x := newCandidate(source, id, get("TITLE"), get("ARTIST"), get("ALBUM"), ms)
		x.NumericID = numeric
		if track > 0 {
			x.Tags["TRACKNUMBER"] = []string{strconv.Itoa(track)}
		}
		out.Tracks = append(out.Tracks, x)
	}
	out.Count = len(out.Tracks)
	if out.Count == 0 {
		return out, errors.New("曲目表没有歌曲")
	}
	return out, nil
}
