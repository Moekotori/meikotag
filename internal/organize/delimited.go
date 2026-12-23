package organize

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"

	"meikotag/internal/media"
)

// Only claim a delimited list when there is an actual title column and
// another known field. A comma in an ordinary song title is not a table.
func delimited(text string) ([]Track, bool, error) {
	header, _, _ := strings.Cut(text, "\n")
	for _, sep := range []rune{'\t', ',', ';'} {
		if !strings.ContainsRune(header, sep) {
			continue
		}
		in := csv.NewReader(strings.NewReader(text))
		in.Comma = sep
		// A tab is itself whitespace. Trimming before CSV parsing would
		// swallow an empty TSV cell and shift every following column.
		in.TrimLeadingSpace = sep != '\t'
		in.ReuseRecord = true
		h, err := in.Read()
		if err != nil || len(h) < 2 {
			continue
		}
		keys := make([]string, len(h))
		seen := map[string]bool{}
		dup := ""
		for i, v := range h {
			key := field(v)
			if key == "" {
				continue
			}
			if seen[key] {
				dup = key
			}
			seen[key] = true
			keys[i] = key
		}
		if !seen["TITLE"] || len(seen) < 2 {
			continue
		}
		if len(keys) > 64 || dup != "" {
			return nil, true, errors.New("曲目表列数超过 64 或包含重复字段")
		}
		var tracks []Track
		for {
			row, e := in.Read()
			if e == io.EOF {
				break
			}
			if e != nil {
				return nil, true, fmt.Errorf("曲目表第 %d 条记录的引号或列数异常", len(tracks)+1)
			}
			t := Track{Tags: media.Tags{}}
			for i, v := range row {
				if len(v) > 8192 {
					return nil, true, errors.New("曲目表字段过长")
				}
				switch keys[i] {
				case "TITLE", "ARTIST":
					if v = strings.TrimSpace(v); v != "" {
						t.Tags[keys[i]] = []string{v}
					}
				default:
					put(&t, keys[i], v)
				}
			}
			if t.Tags.First("TITLE") == "" {
				continue
			}
			if len(tracks) >= 2000 {
				return nil, true, errors.New("单份曲目表最多 2,000 首")
			}
			tracks = append(tracks, t)
		}
		if len(tracks) == 0 {
			return nil, true, errors.New("曲目表中没有有效曲名")
		}
		return tracks, true, nil
	}
	return nil, false, nil
}
