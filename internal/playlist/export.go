package playlist

import (
	"errors"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// RelativeEntry is independent of the OS line separator. A leading # would
// be a directive, and a leading space may be trimmed by other players.
func RelativeEntry(dir, source string) (string, error) {
	if !filepath.IsAbs(dir) || !filepath.IsAbs(source) || !utf8.ValidString(source) || strings.ContainsAny(source, "\r\n\x00") || strings.TrimRight(source, " \t") != source {
		return "", errors.New("无法表示歌单中的本地路径")
	}
	rel, err := filepath.Rel(dir, source)
	if err != nil || rel == "." || filepath.IsAbs(rel) {
		return "", errors.New("歌曲和歌单需要位于同一盘符或共享目录")
	}
	rel = filepath.ToSlash(rel)
	if strings.ContainsAny(rel, "\r\n\x00") || !utf8.ValidString(rel) {
		return "", errors.New("歌单路径包含无效字符")
	}
	if strings.HasPrefix(rel, "#") || strings.HasPrefix(rel, " ") || strings.HasPrefix(rel, "\t") || strings.Contains(rel, ":") {
		rel = "./" + rel
	}
	return rel, nil
}
