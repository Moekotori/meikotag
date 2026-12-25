package media

import (
	"context"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"unicode/utf8"
)

// PhysicalField is a read-only snapshot. Empty Draft or Candidate means
// the layer leaves this logical field untouched, "清除" is an explicit edit.
type PhysicalField struct {
	Key, Source, Original, Draft, Candidate, Target, Note string
}
type PhysicalReport struct {
	Fields               []PhysicalField
	Destination, Warning string
}
type physicalTable struct {
	PhysicalReport
	record                 Record
	draft, candidate, next Tags
	seen                   map[string]bool
	limit                  int
}

func previewValues(v []string) string {
	var text strings.Builder
	for i, value := range v {
		if i > 0 {
			text.WriteString("  ·  ")
		}
		if text.Len()+len(value) > 4096 {
			n := max(0, 4096-text.Len())
			for n > 0 && !utf8.RuneStart(value[n]) {
				n--
			}
			text.WriteString(value[:n])
			text.WriteString("…")
			break
		}
		text.WriteString(value)
	}
	return text.String()
}
func layer(t Tags, key string) string {
	v, ok := t[key]
	if !ok {
		return ""
	}
	if len(v) == 0 {
		return "清除"
	}
	return previewValues(v)
}

func (p *physicalTable) add(key, source, value string) {
	if p.limit <= 0 || len(p.Fields) >= 8192 {
		p.Warning = "项目过多，仅显示前一部分"
		return
	}
	p.seen[key] = true
	r := p.record
	x := PhysicalField{Key: key, Source: source, Original: previewValues([]string{value}), Draft: layer(p.draft, key), Candidate: layer(p.candidate, key)}
	if _, edited := p.next[key]; edited {
		x.Target, x.Note = r.physicalTarget(key, p.next, p.Destination)
	}
	switch {
	case r.Tags.ConflictingValue(key) || key == "RATING" && r.popmCount > 0 && len(r.Tags[key]) > 1:
		x.Note = "存在不同值或多个账户，请先核对"
	case strings.HasPrefix(source, "ID3v1"):
		if value != r.Tags.First(key) {
			x.Note = "旧版与有效值不同，优先读取 ID3v2"
		}
		if x.Target != "" {
			x.Note = "旧版仅同步可无损表示的内容，无法容纳时清空对应旧字段"
		}
	}
	p.limit -= len(source) + len(key) + len(x.Original) + len(x.Draft) + len(x.Candidate) + 256
	p.Fields = append(p.Fields, x)
}

func (r Record) physicalTarget(k string, t Tags, dest string) (string, string) {
	if dest == "独立标签" {
		return dest + " · " + k, "其他播放器通常不会读取 .meikotag 文件"
	}
	if k == "PICTURE" {
		return dest + " · 封面", ""
	}
	if r.nativeMP3 || isChunked(r.Format) || r.EmbeddedFields() == "ID3" {
		v := r.id3Version
		if v == 0 {
			v = 4
		}
		prefix := fmt.Sprintf("ID3v2.%d · ", v)
		if k == "RATING" && r.popmCount > 0 {
			return prefix + "POPM", "评分按 0–255 取整，保留账户和播放计数"
		}
		if role, musician := roleLabel(k); role != "" {
			if v == 3 {
				return prefix + "IPLS", ""
			}
			if musician {
				return prefix + "TMCL", ""
			}
			return prefix + "TIPL", ""
		}
		if k == "DATE" && v == 3 {
			return prefix + "TYER / TDAT / TIME", ""
		}
		if k == "ORIGINALDATE" && v == 3 && len(t.First(k)) == 4 {
			return prefix + "TORY", ""
		}
		if IsLyrics(k) && !strings.HasPrefix(k, "SYLT:") {
			return prefix + "USLT", ""
		}
		if strings.HasPrefix(k, "SYLT:") {
			return prefix + "SYLT", ""
		}
		if k == "MUSICBRAINZ_TRACKID" {
			return prefix + "UFID", ""
		}
		for _, pair := range numberFields {
			if k == pair.total && (layer(t, pair.n) != "清除" && (r.Tags.First(pair.n) != "" || t.First(pair.n) != "")) {
				k = pair.n
			}
		}
		for id, key := range id3Keys {
			if key == k && id != "TYER" && id != "TORY" && !(v == 3 && (id == "TDRL" || id == "TDOR" || id == "TMOO")) {
				return prefix + id, ""
			}
		}
		return prefix + "TXXX · " + id3CustomName(k), "部分播放器会忽略自定义描述"
	}
	if isPerformer(k) && (vorbisComments(r.Format) || isMP4(r.Format)) {
		k = "PERFORMER"
	}
	if isMP4(r.Format) {
		if native := mp4Native(k); native != "" {
			return "MP4 · " + native, ""
		}
		return "MP4 · ---- · " + id3CustomName(diskName(k)), "自定义项的支持取决于播放器"
	}
	if vorbisComments(r.Format) {
		return "Vorbis · " + k, ""
	}
	return dest + " · " + k, "具体存储由容器决定"
}

func mp4Native(k string) string {
	switch k {
	case "TITLE":
		return "©nam"
	case "ALBUM":
		return "©alb"
	case "ARTIST":
		return "©ART"
	case "ALBUMARTIST":
		return "aART"
	case "TRACKNUMBER", "TRACKTOTAL":
		return "trkn"
	case "DISCNUMBER", "DISCTOTAL":
		return "disk"
	case "GENRE":
		return "©gen"
	case "DATE":
		return "©day"
	case "LYRICS":
		return "©lyr"
	case "COMMENT":
		return "©cmt"
	case "COMPOSER":
		return "©wrt"
	case "COMPILATION":
		return "cpil"
	case "BPM":
		return "tmpo"
	case "WORK":
		return "©wrk"
	case "MOVEMENT":
		return "©mvn"
	case "MOVEMENTNUMBER":
		return "©mvi"
	case "MOVEMENTTOTAL":
		return "©mvc"
	case "SHOWMOVEMENT":
		return "shwm"
	case "TITLESORT":
		return "sonm"
	case "ARTISTSORT":
		return "soar"
	case "ALBUMSORT":
		return "soal"
	case "ALBUMARTISTSORT":
		return "soaa"
	case "ENCODING":
		return "©too"
	case "GROUPING":
		return "©grp"
	}
	return ""
}

func DescribePhysical(ctx context.Context, r Record, draft, candidate Patch) (PhysicalReport, error) {
	if err := ctx.Err(); err != nil {
		return PhysicalReport{}, err
	}
	if err := sameFile(r.Path, r.Stamp); err != nil {
		return PhysicalReport{}, err
	}
	all := Tags{}
	maps.Copy(all, draft.Tags)
	maps.Copy(all, candidate.Tags)
	p := physicalTable{record: r, draft: draft.Tags, candidate: candidate.Tags, next: all, seen: map[string]bool{}, limit: 12 << 20}
	p.Destination = r.Format
	if r.UsesCompanion(Patch{Tags: all, ChangeCover: draft.ChangeCover || candidate.ChangeCover}) {
		p.Destination = "独立标签"
	}
	p.Warning = r.Tags.CreditChange(all)
	f, e := os.Open(r.Path)
	if e != nil {
		return PhysicalReport{}, e
	}
	defer f.Close()
	if e = p.readPhysical(ctx, f); e != nil {
		return PhysicalReport{}, e
	}
	keys := maps.Clone(all)
	maps.Copy(keys, r.Tags)
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		if p.seen[k] {
			continue
		}
		src := r.Format + " · " + k
		if r.ExternalTags() {
			src = "独立标签 · " + k
		}
		if isMP4(r.Format) && mp4Native(k) != "" {
			src = "MP4 · " + mp4Native(k)
		}
		if len(r.Tags[k]) == 0 {
			src = "新增"
		}
		p.add(k, src, previewValues(r.Tags[k]))
	}
	if r.HasCover || draft.ChangeCover || candidate.ChangeCover {
		cover := func(has bool) string {
			if has {
				return "已嵌入"
			}
			return "无"
		}
		x := PhysicalField{Key: "PICTURE", Source: r.Format + " · 封面", Original: cover(r.HasCover)}
		if draft.ChangeCover {
			x.Draft = cover(len(draft.Cover) > 0)
		}
		if candidate.ChangeCover {
			x.Candidate = cover(len(candidate.Cover) > 0)
		}
		if draft.ChangeCover || candidate.ChangeCover {
			x.Target = p.Destination + " · 封面"
		}
		p.Fields = append(p.Fields, x)
	}
	if e = ctx.Err(); e != nil {
		return PhysicalReport{}, e
	}
	return p.PhysicalReport, sameFile(r.Path, r.Stamp)
}
