package organize

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"

	"meikotag/internal/media"
)

// ArchiveTemplate builds paths only. Literal separators belong to the
// template; metadata cannot add directories or navigate above the root.
type ArchiveTemplate struct{ parts [][]nameGroup }
type nameGroup struct {
	optional bool
	values   []namePart
}
type namePart struct {
	lit   string
	keys  []string
	width int
}

func archiveKey(k string) string {
	switch strings.TrimSpace(k) {
	case "年份", "年", "YEAR", "year":
		return "YEAR"
	case "日期":
		return "DATE"
	case "目录号", "厂牌目录号":
		return "CATALOGNUMBER"
	case "条码":
		return "BARCODE"
	case "作品":
		return "WORK"
	case "乐章":
		return "MOVEMENT"
	case "乐章号":
		return "MOVEMENTNUMBER"
	case "总乐章数":
		return "MOVEMENTTOTAL"
	case "版本":
		return "VERSION"
	case "演奏", "演奏者":
		return "PERFORMER"
	case "指挥":
		return "CONDUCTOR"
	case "碟片副标题":
		return "DISCSUBTITLE"
	case "介质":
		return "MEDIA"
	case "发行地":
		return "RELEASECOUNTRY"
	case "文件名":
		return "@FILE"
	}
	if key := field(k); key != "" && key != "TIME" {
		return key
	}
	key := FieldKey(k)
	if key == "@FILE" {
		return key
	}
	if validField(key, false) != nil || key != strings.TrimSpace(k) {
		return ""
	}
	return key
}
func compileGroup(text string, optional bool) (nameGroup, error) {
	g := nameGroup{optional: optional}
	for _, m := range variable.FindAllStringSubmatch(text, -1) {
		lit, rest, _ := strings.Cut(text, m[0])
		if strings.ContainsAny(lit, "{}[]") || unsafeName.MatchString(lit) {
			return g, errors.New("模板中含有未配对的括号或非法字符")
		}
		width, _ := strconv.Atoi(m[2])
		part := namePart{lit: lit, width: width}
		for _, k := range strings.Split(m[1], "|") {
			key := archiveKey(k)
			if key == "" {
				return g, fmt.Errorf("无法识别模板字段 %s", k)
			}
			if width > 0 && key != "TRACKNUMBER" && key != "DISCNUMBER" && key != "MOVEMENTNUMBER" {
				return g, errors.New("仅音轨号、碟号和乐章号支持补零")
			}
			part.keys = append(part.keys, key)
		}
		g.values = append(g.values, part)
		text = rest
	}
	if strings.ContainsAny(text, "{}[]") || unsafeName.MatchString(text) || optional && len(g.values) == 0 {
		return g, errors.New("请检查条件段或非法字符")
	}
	if text != "" {
		g.values = append(g.values, namePart{lit: text})
	}
	return g, nil
}

// CompileArchive accepts [optional text {field}] and {preferred|fallback}.
// Groups do not nest or cross a directory separator.
func CompileArchive(pattern string) (*ArchiveTemplate, error) {
	if len(pattern) > 1024 {
		return nil, errors.New("目录模板请限制在 1,024 字节内")
	}
	components := strings.Split(strings.ReplaceAll(pattern, "\\", "/"), "/")
	if len(components) > 16 {
		return nil, errors.New("目录模板最多 16 层")
	}
	out := &ArchiveTemplate{}
	for i, text := range components {
		if strings.TrimSpace(text) == "" || text == "." || text == ".." {
			return nil, errors.New("请使用相对目录，不能包含空目录、. 或 ..")
		}
		if i == len(components)-1 && !variable.MatchString(text) {
			return nil, errors.New("文件名至少需要一个字段，请省略扩展名")
		}
		var groups []nameGroup
		for text != "" {
			left, right, more := strings.Cut(text, "[")
			if left != "" {
				g, e := compileGroup(left, false)
				if e != nil {
					return nil, e
				}
				groups = append(groups, g)
			}
			if !more {
				break
			}
			inner, after, ok := strings.Cut(right, "]")
			if !ok || strings.Contains(inner, "[") {
				return nil, errors.New("请检查方括号，条件段不能嵌套或跨目录")
			}
			g, e := compileGroup(inner, true)
			if e != nil {
				return nil, e
			}
			groups = append(groups, g)
			text = after
		}
		out.parts = append(out.parts, groups)
	}
	return out, nil
}

func archiveValue(k string, r media.Record, width int) (string, error) {
	if k == "@FILE" {
		return strings.TrimSuffix(filepath.Base(r.Path), filepath.Ext(r.Path)), nil
	}
	if r.Tags.ConflictingValue(k) {
		return "", fmt.Errorf("%s 存在冲突", k)
	}
	raw := strings.TrimSpace(strings.Join(r.Tags[k], "、"))
	if k == "YEAR" {
		raw = r.Tags.First("DATE")
		if len(raw) < 4 {
			return "", nil
		}
		if _, e := strconv.Atoi(raw[:4]); e != nil {
			return "", nil
		}
		raw = raw[:4]
	}
	if raw != "" && (k == "TRACKNUMBER" || k == "DISCNUMBER" || k == "MOVEMENTNUMBER") {
		raw = number(raw)
		if raw == "" {
			return "", fmt.Errorf("%s 编号无效", k)
		}
		if width > 0 {
			n, _ := strconv.Atoi(raw)
			raw = fmt.Sprintf("%0*d", width, n)
		}
	}
	return raw, nil
}
func (g nameGroup) render(r media.Record) (string, error) {
	var b strings.Builder
	for _, part := range g.values {
		b.WriteString(part.lit)
		if len(part.keys) == 0 {
			continue
		}
		value := ""
		for _, key := range part.keys {
			v, err := archiveValue(key, r, part.width)
			if err != nil {
				return "", err
			}
			if v != "" {
				value = v
				break
			}
		}
		if value == "" {
			if g.optional {
				return "", nil
			}
			return "", fmt.Errorf("缺少字段 %s", strings.Join(part.keys, " 或 "))
		}
		if value == "." || value == ".." {
			return "", errors.New("字段不能使用 . 或 .. 作为路径分量")
		}
		if len(value) > 1024 {
			return "", errors.New("字段过长，无法作为文件名")
		}
		b.WriteString(unsafeName.ReplaceAllString(value, "_"))
	}
	return b.String(), nil
}

func (t *ArchiveTemplate) Destination(root string, r media.Record) (string, error) {
	var parts []string
	for i, groups := range t.parts {
		var b strings.Builder
		for _, group := range groups {
			text, err := group.render(r)
			if err != nil {
				return "", err
			}
			b.WriteString(text)
		}
		leaf := strings.TrimSpace(b.String())
		last := i == len(t.parts)-1
		if leaf == "" && !last {
			continue
		}
		leaf = strings.TrimRight(leaf, " .")
		if leaf == "" || strings.EqualFold(leaf, media.BackupFolder) {
			return "", errors.New("目录或文件名为空或与备份目录冲突")
		}
		if last {
			leaf += filepath.Ext(r.Path)
		}
		if device.MatchString(leaf) || !filepath.IsLocal(leaf) || filepath.Base(leaf) != leaf || len(utf16.Encode([]rune(leaf))) > 255 {
			return "", errors.New("路径分量过长或为系统保留名称")
		}
		parts = append(parts, leaf)
	}
	rel := filepath.Join(parts...)
	if !filepath.IsLocal(rel) {
		return "", errors.New("生成的路径越过归档目录")
	}
	return filepath.Join(root, rel), nil
}

func CompileConditionalName(pattern string) (*Template, error) {
	t, err := CompileArchive(pattern)
	if err != nil {
		return nil, err
	}
	if len(t.parts) != 1 {
		return nil, errors.New("同目录更名不能改变目录，请使用归档预览")
	}
	return &Template{conditional: t}, nil
}
