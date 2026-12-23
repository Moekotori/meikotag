package organize

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"meikotag/internal/media"
	"slices"
	"strings"
	"unicode/utf8"
)

const MaxCellRows = 2000
const MaxCellColumns = 32

// ParseCells preserves empty rows in single-column selections. Unlike the
// tracklist importer it never guesses track titles or reorders source rows.
func ParseCells(text string) ([][]string, error) {
	if len(text) > 1<<20 || text == "" || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return nil, errors.New("请粘贴 1 MiB 以内的文本表格")
	}
	text = strings.TrimPrefix(text, "\ufeff")
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = '\t'
	r.FieldsPerRecord = -1
	var rows [][]string
	width := 0
	for {
		start := r.InputOffset()
		item, err := r.Read()
		// csv.Reader silently skips leading empty lines. Count them outside
		// quoted cells so a blank row cannot shift the rest of a paste.
		for start < int64(len(text)) {
			if text[start] == '\n' {
				start++
			} else if strings.HasPrefix(text[start:], "\r\n") {
				start += 2
			} else {
				break
			}
			rows = append(rows, nil)
			if len(rows) > MaxCellRows+1 {
				return nil, errors.New("行数超过 2,000 首")
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("第 %d 行的引号不完整", len(rows)+1)
		}
		if width == 0 {
			width = len(item)
		}
		if len(item) != width || width > MaxCellColumns {
			return nil, fmt.Errorf("第 %d 行列数不一致或超过 32 列", len(rows)+1)
		}
		rows = append(rows, item)
		if len(rows) > MaxCellRows+1 {
			return nil, errors.New("行数超过 2,000 首")
		}
	}
	if width == 0 {
		return nil, errors.New("表格中没有可用的单元格")
	}
	for i, row := range rows {
		if row == nil {
			rows[i] = make([]string, width)
		}
	}
	return rows, nil
}

func CellColumns(keys []string) ([]string, error) {
	out := make([]string, len(keys))
	seen := map[string]bool{}
	for i, k := range keys {
		if strings.TrimSpace(k) == "" {
			continue
		}
		name := FieldKey(k)
		if mapped := field(k); mapped != "" && mapped != "TIME" && !media.IsLyrics(name) {
			name = mapped
		}
		if err := validField(name, false); err != nil {
			return nil, fmt.Errorf("第 %d 列 · %w", i+1, err)
		}
		if seen[name] {
			return nil, fmt.Errorf("目标字段 %s 重复", name)
		}
		out[i] = name
		seen[name] = true
	}
	if len(seen) == 0 {
		return nil, errors.New("请至少选择一个目标字段")
	}
	return out, nil
}

func CellPatch(input, values media.Tags, onlyEmpty bool) (media.Patch, error) {
	p := media.Patch{Tags: media.Tags{}}
	for k, v := range values {
		if input.ConflictingValue(k) {
			return media.Patch{}, fmt.Errorf("%s 有多个值，请先核对", k)
		}
		if onlyEmpty && len(input[k]) > 0 {
			continue
		}
		if !slices.Equal(input[k], v) {
			p.Tags[k] = v
		}
	}
	return p, p.Validate()
}
