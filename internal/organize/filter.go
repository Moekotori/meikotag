package organize

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"
	"meikotag/internal/media"
)

// Fields prefixed with @ describe the file, not editable text tags.
const MaxConditions = 12

type Condition struct{ Field, Op, Value, High string }
type Filter struct {
	Any  bool
	Rows []Condition
}
type criterion struct {
	Condition
	re        *regexp.Regexp
	low, high float64
}
type Predicate struct {
	any    bool
	tests  []criterion
	detail bool
}

func validField(key string, readOnly bool) error {
	if strings.HasPrefix(key, "@") {
		if readOnly {
			switch key {
			case "@FILE", "@FOLDER", "@FORMAT", "@KBPS", "@RATE", "@BITS", "@TIME", "@SIZE", "@COVER", "@LYRICS":
				return nil
			}
		}
		return errors.New("请选择可用字段")
	}
	if key == "" || strings.HasPrefix(key, "$") || media.IsLyrics(key) || key == "METADATA_BLOCK_PICTURE" || key == "COVERART" || key == "COVERARTMIME" || key == "PICTURE" {
		return errors.New("请选择文本字段，歌词和图片请用专用编辑器")
	}
	return (media.Patch{Tags: media.Tags{key: nil}}).Validate()
}

func FieldKey(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

func NeedsTags(key string) bool {
	return key != "TITLE" && key != "ALBUM" && key != "ARTIST" && !strings.HasPrefix(key, "@")
}

// An explicit nil value overrides the summary when a draft cleared a tag.
func Values(t media.Summary, tags media.Tags, key string) []string {
	if v, ok := tags[key]; ok && !strings.HasPrefix(key, "@") {
		return v
	}
	var s string
	switch key {
	case "TITLE":
		s = t.Title
	case "ARTIST":
		s = t.Artist
	case "ALBUM":
		s = t.Album
	case "@FORMAT":
		s = t.Format
	case "@FOLDER":
		s = filepath.Dir(t.Path)
	case "@FILE":
		s = filepath.Base(t.Path)
	case "@COVER":
		if t.HasCover {
			s = "有"
		}
	case "@LYRICS":
		if t.HasLyrics {
			s = "有"
		}
	case "@TIME":
		if t.Millis > 0 {
			s = strconv.FormatFloat(float64(t.Millis)/1000, 'f', -1, 64)
		}
	case "@SIZE":
		if t.Size > 0 {
			s = strconv.FormatFloat(float64(t.Size)/(1<<20), 'f', 3, 64)
		}
	case "@BITS":
		if t.Bits > 0 {
			s = strconv.Itoa(t.Bits)
		}
	case "@RATE":
		if t.Rate > 0 {
			s = strconv.Itoa(t.Rate)
		}
	case "@KBPS":
		if t.Kbps > 0 {
			s = strconv.Itoa(t.Kbps)
		}
	}
	if s == "" {
		return nil
	}
	return []string{s}
}

func NumericValue(key, s string) (float64, bool) {
	if key == "TRACKNUMBER" || key == "DISCNUMBER" {
		s, _, _ = strings.Cut(s, "/")
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v, err == nil && !math.IsNaN(v) && !math.IsInf(v, 0)
}

func (f Filter) Compile() (*Predicate, error) {
	if len(f.Rows) > MaxConditions {
		return nil, fmt.Errorf("最多使用 %d 个条件", MaxConditions)
	}
	p := &Predicate{any: f.Any}
	for i, row := range f.Rows {
		row.Field = FieldKey(row.Field)
		if err := validField(row.Field, true); err != nil {
			return nil, fmt.Errorf("条件 %d · %w", i+1, err)
		}
		if len(row.Value) > 2048 || len(row.High) > 128 {
			return nil, fmt.Errorf("条件 %d 过长", i+1)
		}
		c := criterion{Condition: row}
		if row.Op != "empty" && row.Op != "set" && strings.TrimSpace(row.Value) == "" {
			return nil, fmt.Errorf("请填写条件 %d 的值", i+1)
		}
		switch row.Op {
		case "empty", "set":
		case "has", "not", "is", "prefix", "suffix":
			c.Value = fold(row.Value)
		case "regex":
			r, err := regexp.Compile(row.Value)
			if err != nil {
				return nil, fmt.Errorf("条件 %d 的正则表达式无效 · %w", i+1, err)
			}
			c.re = r
		case "gt", "lt", "range":
			var ok bool
			c.low, ok = NumericValue("", row.Value)
			if !ok {
				return nil, fmt.Errorf("条件 %d 需要数值", i+1)
			}
			if row.Op == "range" {
				c.high, ok = NumericValue("", row.High)
				if !ok || c.high < c.low {
					return nil, fmt.Errorf("条件 %d 的上限应大于或等于下限", i+1)
				}
			}
		default:
			return nil, fmt.Errorf("条件 %d 的比较方式无效", i+1)
		}
		p.detail = p.detail || NeedsTags(row.Field) || row.Field == "ARTIST" && row.Op != "set" && row.Op != "empty"
		p.tests = append(p.tests, c)
	}
	return p, nil
}
func fold(s string) string           { return strings.ToLower(norm.NFKC.String(s)) }
func (p *Predicate) NeedsTags() bool { return p != nil && p.detail }
func (p *Predicate) Match(t media.Summary, tags media.Tags) bool {
	ok, _ := p.Evaluate(t, tags)
	return ok
}

// Evaluate identifies the condition that decided an OR match or an AND
// rejection. When all conditions agreed, show the first requested field.
func (p *Predicate) Evaluate(t media.Summary, tags media.Tags) (bool, string) {
	if p == nil || len(p.tests) == 0 {
		return true, ""
	}
	for _, c := range p.tests {
		if c.match(Values(t, tags, c.Field)) == p.any {
			return p.any, c.Field
		}
	}
	return !p.any, p.tests[0].Field
}
func (c criterion) match(values []string) bool {
	for _, s := range values {
		if strings.TrimSpace(s) == "" {
			continue
		}
		switch c.Op {
		case "empty":
			return false
		case "set":
			return true
		case "is":
			if fold(s) == c.Value {
				return true
			}
		case "has", "not":
			if strings.Contains(fold(s), c.Value) {
				return c.Op == "has"
			}
		case "prefix":
			if strings.HasPrefix(fold(s), c.Value) {
				return true
			}
		case "suffix":
			if strings.HasSuffix(fold(s), c.Value) {
				return true
			}
		case "regex":
			if c.re.MatchString(s) {
				return true
			}
		case "gt", "lt", "range":
			v, ok := NumericValue(c.Field, s)
			if ok && (c.Op == "gt" && v > c.low || c.Op == "lt" && v < c.low || c.Op == "range" && v >= c.low && v <= c.high) {
				return true
			}
		}
	}
	return c.Op == "empty" || c.Op == "not"
}
