package organize

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/text/width"
	"meikotag/internal/media"
)

const MaxActions = 16
const maxValues = 512
const ruleTextLimit = 512 << 10

type Action struct {
	Field, Op, From, To string
	Disabled            bool
}

type Rules struct {
	Where Filter
	Steps []Action
}

type instruction struct {
	Action
	re *regexp.Regexp
}
type Program struct {
	guard *Predicate
	code  []instruction
}

func (r Rules) Compile() (*Program, error) {
	if len(r.Steps) > MaxActions {
		return nil, fmt.Errorf("每组最多 %d 个操作", MaxActions)
	}
	where, err := r.Where.Compile()
	if err != nil {
		return nil, err
	}
	p := &Program{guard: where}
	for i, step := range r.Steps {
		if step.Disabled {
			continue
		}
		step.Field = FieldKey(step.Field)
		if err := validField(step.Field, false); err != nil {
			return nil, fmt.Errorf("操作 %d · %w", i+1, err)
		}
		if len(step.From)+len(step.To) > 8192 {
			return nil, fmt.Errorf("操作 %d 的内容过长", i+1)
		}
		cmd := instruction{Action: step}
		switch step.Op {
		case "clear", "trim", "narrow", "unique", "upper", "lower", "s2t", "t2s":
		case "copy", "copyEmpty":
			cmd.From = FieldKey(step.From)
			if err := validField(cmd.From, true); err != nil {
				return nil, fmt.Errorf("操作 %d 的来源字段无效", i+1)
			}
			if cmd.From == step.Field {
				return nil, fmt.Errorf("操作 %d 的来源和目标字段相同", i+1)
			}
		case "set", "fill", "append", "prefix", "suffix", "replace", "split", "join", "regex":
			if step.From == "" {
				return nil, fmt.Errorf("请填写操作 %d 的内容，删除整个字段请使用「清除字段」", i+1)
			}
			if step.Op == "regex" {
				if len(step.From) > 2048 || len(step.To) > 2048 {
					return nil, errors.New("正则表达式或替换文本过长")
				}
				cmd.re, err = regexp.Compile(step.From)
				if err != nil {
					return nil, fmt.Errorf("操作 %d 的正则表达式无效 · %w", i+1, err)
				}
				if cmd.re.NumSubexp() > 24 {
					return nil, errors.New("每个表达式最多使用 24 个捕获组")
				}
			}
		case "encoding":
			if !knownCharset(step.From) || !knownCharset(step.To) || step.From == step.To {
				return nil, fmt.Errorf("操作 %d 请选择不同的原显示编码和正确编码", i+1)
			}
		default:
			return nil, fmt.Errorf("操作 %d 无效", i+1)
		}
		p.code = append(p.code, cmd)
	}
	if len(p.code) == 0 {
		return nil, errors.New("请至少启用一个操作")
	}
	return p, nil
}

func (p *Program) Deletes() bool {
	for _, cmd := range p.code {
		if cmd.Op == "clear" {
			return true
		}
	}
	return false
}

// Conditions see the input snapshot. Each instruction sees all preceding
// changes, including explicit removals. Only the final differences survive.
func (p *Program) Apply(t media.Summary, input media.Tags) (media.Patch, string, error) {
	if !p.guard.Match(t, input) {
		return media.Patch{}, "未满足条件", nil
	}
	out := media.Patch{Tags: media.Tags{}}
	current := func(k string) []string {
		if v, ok := out.Tags[k]; ok {
			return v
		}
		return Values(t, input, k)
	}
	for i, cmd := range p.code {
		key := cmd.Field
		before := current(key)
		if input.ConflictingID(key) || (cmd.Op == "copy" || cmd.Op == "copyEmpty") && input.ConflictingID(cmd.From) {
			return media.Patch{}, "", errors.New("MusicBrainz 标识有冲突，请在扩展页先选择保留的 ID")
		}
		var values []string
		var err error
		switch cmd.Op {
		case "copy", "copyEmpty":
			if cmd.Op == "copyEmpty" && len(before) > 0 {
				continue
			}
			values = current(cmd.From)
			if len(values) == 0 {
				continue
			}
		case "set", "fill", "append":
			if cmd.Op == "fill" && len(before) > 0 {
				continue
			}
			if key == "COMMENT" || strings.HasPrefix(key, "COMMENT:") {
				values = []string{cmd.From}
			} else {
				values = splitValues(cmd.From, "；")
			}
			if cmd.Op == "append" {
				values = uniqueValues(append(slices.Clone(before), values...))
			}
		case "clear":
		default:
			values, err = cmd.transform(before)
		}
		if err == nil && cmd.Op != "clear" && len(values) == 0 && (len(before) > 0 || cmd.Op == "set" || cmd.Op == "fill" || cmd.Op == "append") {
			err = errors.New("结果为空，需要删除时请显式选择「清除字段」")
		}
		if err == nil {
			err = checkValues(values)
		}
		if err != nil {
			return media.Patch{}, "", fmt.Errorf("第 %d 步 · %s · %w", i+1, key, err)
		}
		if slices.Equal(values, before) {
			continue
		}
		if slices.Equal(values, Values(t, input, key)) {
			delete(out.Tags, key)
		} else {
			out.Tags[key] = values
		}
	}
	if out.Empty() {
		return out, "没有变化", nil
	}
	if err := out.Validate(); err != nil {
		return media.Patch{}, "", err
	}
	return out, fmt.Sprintf("修改 %d 项", len(out.Tags)), nil
}
func checkValues(vs []string) error {
	if len(vs) > maxValues {
		return errors.New("单个字段的值太多")
	}
	total := 0
	for _, v := range vs {
		total += len(v)
		if total > ruleTextLimit {
			return errors.New("规则处理的单个字段超过 512 KiB")
		}
		if strings.TrimSpace(v) == "" {
			return errors.New("结果包含空值，请调整规则")
		}
	}
	return nil
}
func uniqueValues(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		key := fold(strings.TrimSpace(v))
		if !seen[key] && key != "" {
			out = append(out, v)
			seen[key] = true
		}
	}
	return out
}
func splitValues(v, sep string) []string {
	out := strings.SplitN(v, sep, maxValues+1)
	for i := range out {
		out[i] = strings.TrimSpace(out[i])
	}
	return out
}

func (cmd instruction) transform(vs []string) ([]string, error) {
	if len(vs) == 0 {
		return nil, nil
	}
	if err := checkValues(vs); err != nil {
		return nil, err
	}
	if cmd.Op == "join" {
		if (len(vs)-1)*len(cmd.From) > ruleTextLimit {
			return nil, errors.New("合并结果过长")
		}
		return []string{strings.Join(vs, cmd.From)}, nil
	}
	out := make([]string, 0, len(vs))
	remaining := ruleTextLimit
	var err error
	for _, v := range vs {
		switch cmd.Op {
		case "trim":
			v = strings.Join(strings.Fields(v), " ")
		case "narrow":
			v = width.Narrow.String(v)
		case "lower":
			v = strings.ToLower(v)
		case "upper":
			v = strings.ToUpper(v)
		case "prefix":
			v = cmd.From + v
		case "suffix":
			v += cmd.From
		case "replace":
			if len(v)+strings.Count(v, cmd.From)*(len(cmd.To)-len(cmd.From)) > remaining {
				return nil, errors.New("替换结果过长")
			}
			v = strings.ReplaceAll(v, cmd.From, cmd.To)
		case "regex":
			v, err = cmd.expand(v)
		case "encoding":
			v, err = Recode(v, cmd.From, cmd.To)
		case "s2t", "t2s":
			v, err = convertHan(v, cmd.Op == "s2t")
		case "split":
			out = append(out, splitValues(v, cmd.From)...)
			if len(out) > maxValues {
				return nil, errors.New("拆分结果太多")
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		remaining -= len(v)
		if remaining < 0 {
			return nil, errors.New("处理后的字段超过 512 KiB")
		}
		out = append(out, v)
	}
	if cmd.Op == "unique" {
		return uniqueValues(out), nil
	}
	return out, nil
}
func (cmd instruction) expand(s string) (string, error) {
	matches := cmd.re.FindAllStringSubmatchIndex(s, 8193)
	if len(matches) == 0 {
		return s, nil
	}
	if len(matches) > 8192 {
		return "", errors.New("匹配次数过多，请缩小替换范围")
	}
	buf := make([]byte, 0, len(s))
	start := 0
	for _, m := range matches {
		// Expansion may reference the same capture many times.
		if len(cmd.To)+strings.Count(cmd.To, "$")*(m[1]-m[0]) > 2*ruleTextLimit {
			return "", errors.New("正则展开过长")
		}
		buf = append(buf, s[start:m[0]]...)
		buf = cmd.re.ExpandString(buf, cmd.To, s, m)
		if len(buf) > ruleTextLimit {
			return "", errors.New("替换结果超过 512 KiB")
		}
		start = m[1]
	}
	return string(append(buf, s[start:]...)), nil
}
