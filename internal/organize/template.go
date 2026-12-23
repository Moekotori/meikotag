package organize

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"meikotag/internal/lazyregexp"
	"meikotag/internal/media"
)

type token struct {
	text, key string
	width     int
}
type Template struct {
	conditional *ArchiveTemplate
	parts       []token
	keys        []string
	extract     *regexp.Regexp
}

var variable = lazyregexp.New(`\{([^{}:]+)(?::0?([1-9]))?\}`)
var unsafeName = lazyregexp.New(`[<>:"/\\|?*\x00-\x1f]`)
var device = lazyregexp.New(`(?i)^(?:CON|PRN|AUX|NUL|COM[0-9¹²³]|LPT[0-9¹²³]|CONIN\$|CONOUT\$) *(?:\.|$)`)

// Compile only accepts named placeholders and escaped literals, never
// arbitrary regular expressions or directory components.
func Compile(pattern string, extract bool) (*Template, error) {
	if len(pattern) > 512 || strings.TrimSpace(pattern) == "" {
		return nil, errors.New("请填写 512 字节以内的模板")
	}
	out := &Template{}
	var expr strings.Builder
	expr.WriteString("^")
	seen := map[string]bool{}
	for _, m := range variable.FindAllStringSubmatch(pattern, -1) {
		lit, rest, _ := strings.Cut(pattern, m[0])
		if strings.ContainsAny(lit, "{}") || unsafeName.MatchString(lit) {
			return nil, errors.New("模板只能生成文件名，不能包含路径或非法字符")
		}
		key := field(m[1])
		if key == "" || key == "TIME" {
			return nil, fmt.Errorf("无法识别模板字段 %s", m[0])
		}
		digit := key == "TRACKNUMBER" || key == "DISCNUMBER"
		if m[2] != "" && !digit {
			return nil, errors.New("只有音轨号和碟号支持补零")
		}
		if extract && (seen[key] || len(out.keys) > 0 && lit == "") {
			return nil, errors.New("反向提取时请分隔字段，避免重复")
		}
		seen[key] = true
		width, _ := strconv.Atoi(m[2])
		out.parts = append(out.parts, token{lit, key, width})
		out.keys = append(out.keys, key)
		expr.WriteString(regexp.QuoteMeta(lit))
		if digit {
			expr.WriteString("([0-9]{1,6})")
		} else {
			expr.WriteString("(.+?)")
		}
		pattern = rest
	}
	if len(out.parts) == 0 || strings.ContainsAny(pattern, "{}") || unsafeName.MatchString(pattern) {
		return nil, errors.New("请使用 {曲名} 等字段，省略文件扩展名")
	}
	out.parts = append(out.parts, token{text: pattern})
	if extract {
		expr.WriteString(regexp.QuoteMeta(pattern) + "$")
		var err error
		out.extract, err = regexp.Compile(expr.String())
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (t *Template) Filename(r media.Record) (string, error) {
	if t.conditional != nil {
		return t.conditional.Destination(filepath.Dir(r.Path), r)
	}
	var b strings.Builder
	for _, part := range t.parts {
		b.WriteString(part.text)
		if part.key == "" {
			continue
		}
		val := strings.TrimSpace(strings.Join(r.Tags[part.key], "、"))
		if part.key == "TRACKNUMBER" || part.key == "DISCNUMBER" {
			val = number(val)
			if val != "" && part.width > 0 {
				n, _ := strconv.Atoi(val)
				val = fmt.Sprintf("%0*d", part.width, n)
			}
		}
		if val == "" {
			return "", fmt.Errorf("缺少字段 %s", part.key)
		}
		b.WriteString(unsafeName.ReplaceAllString(val, "_"))
	}
	stem := strings.TrimRight(strings.TrimSpace(b.String()), " .")
	dest := stem + filepath.Ext(r.Path)
	if stem == "" || device.MatchString(dest) || !filepath.IsLocal(dest) || filepath.Base(dest) != dest || len(utf16.Encode([]rune(dest))) > 255 {
		return "", errors.New("文件名过长或为系统保留名称")
	}
	return filepath.Join(filepath.Dir(r.Path), dest), nil
}
func (t *Template) Extract(path string) (media.Tags, error) {
	if t.extract == nil {
		return nil, errors.New("请使用提取模板")
	}
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	m := t.extract.FindStringSubmatch(stem)
	if m == nil {
		return nil, errors.New("文件名不符合模板")
	}
	tags := media.Tags{}
	for i, key := range t.keys {
		v := strings.TrimSpace(m[i+1])
		if key == "TRACKNUMBER" || key == "DISCNUMBER" {
			v = number(v)
		}
		if v == "" {
			return nil, errors.New("提取到了空字段")
		}
		tags[key] = []string{v}
	}
	return tags, nil
}

// Number keeps the visible ordering within each disc, even when several
// discs are interleaved in the sorted library.
func Number(files []media.Record, start, firstDisc int, byDisc, totals bool) []media.Tags {
	counts := map[string]int{}
	position := map[string]int{}
	discs := make([]string, len(files))
	maxDisc := 0
	for i, r := range files {
		disc := strconv.Itoa(firstDisc)
		if byDisc {
			if folder := FolderDisc(r.Path); folder != "" {
				disc = folder
			} else if v := number(r.Tags.First("DISCNUMBER")); v != "" {
				disc = v
			}
		}
		discs[i] = disc
		counts[disc]++
		n, _ := strconv.Atoi(disc)
		maxDisc = max(maxDisc, n)
	}
	out := make([]media.Tags, len(files))
	for i, d := range discs {
		v := media.Tags{"TRACKNUMBER": {strconv.Itoa(start + position[d])}, "DISCNUMBER": {d}}
		position[d]++
		if totals {
			// A selection may start at track 7 or disc 2. Never propose
			// a total below the highest number in that selection.
			v["TRACKTOTAL"] = []string{strconv.Itoa(max(counts[d], start+counts[d]-1))}
			v["DISCTOTAL"] = []string{strconv.Itoa(max(len(counts), maxDisc))}
		}
		out[i] = v
	}
	return out
}
