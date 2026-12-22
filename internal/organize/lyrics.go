package organize

import (
	"errors"
	"strings"

	"meikotag/internal/lyrics"
	"meikotag/internal/media"
)

// Merge only explicit, unambiguous lanes. Do not guess an original from
// translations, user-named tracks, or a backup of the earlier source.
func convertedLyrics(r media.Record, format string) (string, error) {
	tags := r.Tags
	source := ""
	for _, k := range []string{lyrics.Main, "LYRICS:ECHO", lyrics.Word} {
		if strings.TrimSpace(tags.First(k)) != "" {
			source = k
			break
		}
	}
	if source == "" {
		for _, k := range tags.LyricsKeys() {
			if strings.TrimSpace(tags.First(k)) == "" {
				continue
			}
			switch k {
			case "LRC", "YRC", "QRC", "KRC", "TTML", "KARAOKE", "USLT", "SYLT", "SYNCEDLYRICS", "UNSYNCEDLYRICS":
			default:
				if !strings.HasPrefix(k, "SYLT:") {
					continue
				}
			}
			if source != "" {
				return "", errors.New("有多份候选歌词，请选择原始分轨导出")
			}
			source = k
		}
	}
	if source == "" {
		if len(tags.LyricsKeys()) > 0 {
			return "", errors.New("没有可转换的歌词原文，请选择原始分轨导出")
		}
		return "", nil
	}
	for _, key := range []string{source, lyrics.Word, lyrics.Trans, lyrics.Roman, lyrics.Kana, "LYRICS:ECHO"} {
		if len(tags[key]) > 1 {
			return "", errors.New("存在同一轨道的多个版本，请选择原始分轨导出")
		}
	}
	if source != lyrics.Main {
		tags = tags.Copy()
		tags[lyrics.Main] = tags[source]
		delete(tags, source)
	}
	out, err := lyrics.ExportTrack(tags, r.Millis, lyrics.Main, format)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(out) == "" {
		return "", errors.New("转换结果为空，请检查原文")
	}
	if len(out) > lyrics.MaxBytes {
		return "", errors.New("转换后的歌词超过 4 MiB")
	}
	return out, nil
}
