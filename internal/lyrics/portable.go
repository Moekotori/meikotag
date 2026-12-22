package lyrics

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"unicode/utf16"
	"unicode/utf8"
)

// ExportEcho enforces ECHO's portable document bounds. The raw source can
// still be saved or exported separately if it exceeds the portable format.
func ExportEcho(tags map[string][]string, duration int64) (string, error) {
	out, err := buildEcho(tags, duration)
	if err != nil {
		return "", err
	}
	if err = validateEcho(out); err != nil {
		return "", err
	}
	return out, nil
}

func validateEcho(out string) error {
	doc, err := readEcho(out)
	if err != nil {
		return err
	}
	if len(doc.Lines) > 2000 || len(out) > 2_000_000 {
		return errors.New("超过 ECHO 歌词文档的 2,000 行或 2 MB 上限，可导出原文")
	}
	units := 0
	for _, r := range out {
		units += utf16.RuneLen(r)
	}
	if units > 1_000_000 {
		return errors.New("超过 ECHO 文档的 UTF-16 长度限制，可导出原文")
	}
	for i, l := range doc.Lines {
		if len(l.Words) > 160 || utf8.RuneCountInString(l.Text) > 2000 {
			return fmt.Errorf("第 %d 行超过 ECHO 的单行字数或逐字标记上限", i+1)
		}
	}
	return nil
}

// Retain all unedited source metadata such as vocals, alternate texts,
// part names, per-word timing and identifiers when only companions changed.
func mergeCompanionText(source string, tags map[string][]string, split bool) (string, error) {
	d, e := readEcho(source)
	if e != nil {
		return "", e
	}
	before, e := EchoTracks(source)
	if e != nil {
		return "", e
	}
	var root map[string]json.RawMessage
	var rows []map[string]json.RawMessage
	if json.Unmarshal([]byte(source), &root) != nil || json.Unmarshal(root["lines"], &rows) != nil || len(rows) != len(d.Lines) {
		return "", errors.New("ECHO 原稿结构异常")
	}
	byTime := map[int64]int{}
	for i, l := range d.Lines {
		if l.at() >= 0 {
			time := max(0, l.at()-d.Offset)
			if _, found := byTime[time]; found {
				byTime[time] = -1
			} else {
				byTime[time] = i
			}
		}
	}
	changed := false
	for _, field := range [][2]string{{"LYRICS:TRANSLATION", "translation"}, {"LYRICS:ROMANIZATION", "romanization"}, {"LYRICS:KANA", "kana"}} {
		key, name := field[0], field[1]
		values, ok := tags[key]
		if (!split && !ok) || slices.Equal(values, before[key]) {
			continue
		}
		changed = true
		for _, row := range rows {
			if row == nil {
				return "", errors.New("ECHO 原稿存在空行对象")
			}
			delete(row, name)
			if name == "romanization" {
				delete(row, "romanizationWords")
			}
		}
		if len(values) == 0 {
			continue
		}
		for i, l := range Parse(values[0]) {
			if l.Start >= 0 {
				n, found := byTime[l.Start]
				if !found || n < 0 {
					return "", fmt.Errorf("无法将 %s 的 %s 对齐到唯一的原文行", name, Time(l.Start))
				}
				i = n
			}
			if i >= len(rows) || rows[i][name] != nil {
				return "", fmt.Errorf("%s 行数或时间戳与原文不匹配", name)
			}
			v, e := json.Marshal(l.Text)
			if e != nil {
				return "", e
			}
			rows[i][name] = v
		}
	}
	if !changed {
		return source, nil
	}
	root["lines"], e = json.Marshal(rows)
	if e != nil {
		return "", e
	}
	out, e := json.MarshalIndent(root, "", "  ")
	return string(out), e
}
