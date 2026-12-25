package organize

import (
	"errors"
	"fmt"
	"meikotag/internal/match"
	"strconv"
	"strings"
)

// ParseRipperLog reads sector columns, not the rounded display times or
// checksum lines. EAC and XLD both report an inclusive ending sector.
func ParseRipperLog(text string) (match.TOC, error) {
	var toc match.TOC
	if len(text) > 4<<20 {
		return toc, errors.New("抓轨日志过大")
	}
	text = strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
	if !strings.ContainsAny(text, "\r\n|") {
		v := strings.Fields(strings.ReplaceAll(text, "+", " "))
		if len(v) >= 4 && len(v) <= 102 && v[0] == "1" {
			n, _ := strconv.Atoi(v[1])
			if n != len(v)-3 {
				return toc, errors.New("TOC 声明的曲数与起点数量不符")
			}
			toc.LeadOut, _ = strconv.Atoi(v[2])
			for _, s := range v[3:] {
				at, _ := strconv.Atoi(s)
				toc.Starts = append(toc.Starts, at)
			}
			return toc, toc.Validate()
		}
	}
	next := -1
	for n, line := range strings.Split(text, "\n") {
		if !strings.Contains(line, "|") {
			continue
		}
		cols := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
		if len(cols) < 5 {
			continue
		}
		i, err := strconv.Atoi(strings.TrimSpace(cols[0]))
		if err != nil {
			continue
		}
		if !strings.Contains(cols[1], ":") || !strings.Contains(cols[2], ":") {
			continue
		}
		start, es := strconv.Atoi(strings.TrimSpace(cols[3]))
		end, ee := strconv.Atoi(strings.TrimSpace(cols[4]))
		if es != nil || ee != nil || start < 0 || end < start || end >= 999*60*75 || i != len(toc.Starts)+1 || i > 99 || next >= 0 && start != next {
			return match.TOC{}, fmt.Errorf("日志第 %d 行的轨号或扇区不连续，请使用单张音频 CD 的完整 TOC", n+1)
		}
		if len(cols) > 5 && strings.Contains(strings.ToLower(cols[5]), "data") {
			return match.TOC{}, errors.New("请使用仅包含音轨的 TOC")
		}
		toc.Starts = append(toc.Starts, start+150)
		next = end + 1
	}
	if len(toc.Starts) == 0 {
		return toc, errors.New("未找到抓轨日志的起始、结束扇区表，亦可粘贴 MusicBrainz TOC")
	}
	toc.LeadOut = next + 150
	return toc, toc.Validate()
}
