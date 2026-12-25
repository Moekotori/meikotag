package media

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

// Only a validated, full MPEG record can request a version change. Other
// containers can have container-specific rules for the embedded ID3 version.
func (r Record) ID3Version() byte {
	if !r.nativeMP3 {
		return 0
	}
	return r.id3Version
}

func conversionAllowed(t idTag) error {
	if t.unsafe || t.badRoles {
		return errors.New("包含无法无损转换的 ID3 结构")
	}
	var year, day, clock, date int
	for _, f := range t.frames {
		id := string(f.raw[:4])
		if f.raw[8] != 0 || f.raw[9] != 0 || len(f.raw) == 10 {
			return fmt.Errorf("无法安全转换带标志或空的 %s 帧", id)
		}
		switch id {
		case "TYER":
			year++
		case "TDAT":
			day++
		case "TIME":
			clock++
		case "TDRC":
			date++
		case "PRIV", "UFID", "POPM", "PCNT", "APIC":
			continue
		case "SYLT":
			// A rendered lyric omits binary event details and can lose events.
			return errors.New("SYLT 包含原始时间事件，无法保证跨版本保留，请保留原版本")
		}
		if f.key == "" && !peopleFrame(id) {
			return fmt.Errorf("无法无损转换 %s 帧，已保留原版本", id)
		}
		if f.raw[10] > 3 {
			return fmt.Errorf("%s 编码无法识别", id)
		}
	}
	if year+date > 1 || day > 1 || clock > 1 || day != 0 && year == 0 || clock != 0 && day == 0 {
		return errors.New("日期帧不完整或重复，无法无损转换，请先核对日期")
	}
	if day != 0 {
		if len(t.year) != 4 || len(t.dayMonth) != 4 {
			return errors.New("年份或月日字段不完整")
		}
		if _, err := time.Parse("2006-01-02", t.year+"-"+t.dayMonth[2:]+"-"+t.dayMonth[:2]); err != nil {
			return errors.New("月日字段无效，已保留原标签")
		}
	}
	if clock != 0 {
		if _, err := time.Parse("1504", t.clock); err != nil {
			return errors.New("时间字段无效，已保留原标签")
		}
	}
	return nil
}

// A version conversion can re-encode user text without normalizing the
// spelling of its case-sensitive description. Packed totals are handled by
// TRCK and TPOS. Other TXXX frames keep their individual boundaries.
func (f idFrame) convertCustom(enc byte, push func(string, []byte)) bool {
	if string(f.raw[:4]) != "TXXX" {
		return false
	}
	switch f.key {
	case "TRACKNUMBER", "DISCNUMBER", "TRACKTOTAL", "DISCTOTAL", "MOVEMENTNUMBER", "MOVEMENTTOTAL", "MUSICBRAINZ_TRACKID", "ORIGINALDATE":
		return false
	}
	from := frameOrder(f.raw[10], f.raw[11:])
	desc, rest := splitText(from, f.raw[11:])
	payload := append([]byte{enc}, encodeText(enc, desc, true)...)
	payload = append(payload, encodeText(enc, strings.Join(decodeValues(from, rest), "\x00"), false)...)
	push("TXXX", payload)
	return true
}

// PrepareID3 checks frames, flags, roles, pictures and date precision before
// asking for confirmation. SaveGuarded rechecks the source before replacing.
func PrepareID3(ctx context.Context, r Record, target byte) (Patch, string, error) {
	fail := func(err error) (Patch, string, error) { return Patch{}, "", err }
	if r.ID3Version() == 0 || r.id3Version == target || target != 3 && target != 4 {
		return fail(errors.New("请选择另一种 ID3v2.3 或 v2.4 版本"))
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	if err := sameFile(r.Path, r.Stamp); err != nil {
		return fail(err)
	}
	f, err := os.Open(r.Path)
	if err != nil {
		return fail(err)
	}
	defer f.Close()
	src := Record{Summary: r.Summary, Tags: Tags{}}
	l := layout{src: f, r: &src, full: true, preparing: true}
	if err = l.mp3(); err != nil {
		return fail(err)
	}
	if l.tag.version != r.id3Version {
		return fail(ErrChanged)
	}
	if err = conversionAllowed(l.tag); err != nil {
		return fail(err)
	}
	p := Patch{Tags: src.Tags, id3Target: target}
	var multi []string
	for key, vs := range src.Tags {
		if src.Tags.ConflictingValue(key) && !(key == "RATING" && src.popmCount == len(vs)) {
			return fail(fmt.Errorf("%s 存在冲突，请先选择保留值", key))
		}
		if len(vs) > 1 {
			multi = append(multi, key)
		}
	}
	if target == 3 {
		if date := src.Tags.First("DATE"); date != "" {
			ok := false
			for _, form := range []string{"2006", "2006-01-02", "2006-01-02T15:04"} {
				if _, e := time.Parse(form, date); e == nil {
					ok = true
				}
			}
			if !ok {
				return fail(errors.New("此日期精度不能无损转换成 ID3v2.3 年份或完整日期"))
			}
		}
		// v2.3 combines the two people lists. Do not reinterpret an instrument
		// named like an involvement role as a production credit.
		for _, c := range l.tag.credits {
			if k, _ := personKey(c.role, false); k != c.key {
				return fail(errors.New("乐器名称与制作角色同名，不能合并到 IPLS"))
			}
		}
	}
	if src.HasCover {
		for _, frame := range l.tag.frames {
			if string(frame.raw[:4]) != "APIC" {
				continue
			}
			pic, e := readAPIC(frame.raw, l.tag.version)
			if e != nil {
				return fail(e)
			}
			p.Pictures = append(p.Pictures, pic)
		}
		p.Cover, p.ChangeCover = p.Pictures.Patch().Cover, true
	}
	if err = p.Validate(); err != nil {
		return fail(err)
	}
	if err = ctx.Err(); err != nil {
		return fail(err)
	}
	parts := []string{fmt.Sprintf("ID3v2.%d → ID3v2.%d，%d 个字段，%d 张图片，%d 条人员署名。", r.id3Version, target, len(p.Tags), len(p.Pictures), len(l.tag.credits))}
	if target == 3 {
		parts = append(parts, "转为 UTF-16，日期按精度拆分，角色合并到 IPLS。旧设备可能忽略扩展字段。")
	} else {
		parts = append(parts, "转为 UTF-8，日期合并，制作与演奏角色分开保存。")
	}
	if len(multi) > 0 {
		slices.Sort(multi)
		shown := strings.Join(multi[:min(6, len(multi))], "、")
		if len(multi) > 6 {
			shown += " 等"
		}
		parts = append(parts, fmt.Sprintf("%s 共 %d 个多值字段将保留分项，部分旧播放器只显示首项。", shown, len(multi)))
	}
	if v := src.Tags.First("DATE"); v != "" {
		parts = append(parts, "日期保留为 "+v)
	}
	if target == 3 && len(l.tag.credits) > 0 {
		parts = append(parts, "IPLS 保留角色和姓名，旧版不区分乐手与制作名单。")
	}
	return p, strings.Join(parts, "\n"), nil
}
