package organize

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"meikotag/internal/media"
)

var jointCredit = regexp.MustCompile(`(?i)(?:\b(?:feat|ft|featuring|with|vs)\b|[、；;&＆]|\s[/×+]\s)`)

// Only trust an inferred album credit if the release is complete and
// consistent. A release ID can join discs in separate directories.
func (p *Program) CreditWarnings(files []media.Record) []string {
	for _, step := range p.code {
		if step.Field == "ALBUMARTIST" && step.From == "ARTIST" && (step.Op == "copy" || step.Op == "copyEmpty") {
			return reviewCredits(files)
		}
	}
	return nil
}

func trackPair(s, total string) (int, int, bool) {
	return Ordinal(s, total, false)
}

// Ordinal supports both separate totals and legacy 3/12 input. Zero
// indicates a hidden track only when explicitly present, never a disc.
func Ordinal(s, total string, track bool) (int, int, bool) {
	v, inline, combined := strings.Cut(s, "/")
	parse := func(v string) int { n, _ := strconv.Atoi(strings.TrimSpace(v)); return n }
	n, count := parse(v), parse(total)
	if combined {
		t := parse(inline)
		if t <= 0 || count != 0 && count != t {
			return n, count, false
		}
		count = t
	}
	if total != "" && parse(total) <= 0 {
		return n, count, false
	}
	zero := strings.TrimSpace(v)
	return n, count, (n > 0 || track && zero != "" && strings.Trim(zero, "0") == "") && n <= 99999 && count <= 99999 && (count == 0 || n <= count)
}

func reviewCredits(files []media.Record) []string {
	type disc struct {
		total, highest int
		numbers        map[int]bool
	}
	type release struct {
		artist, warning     string
		totalDiscs, highest int
		discs               map[int]*disc
	}
	groups := map[string]*release{}
	refs := make([]*release, len(files))
	for i, r := range files {
		t := r.Tags
		album := fold(strings.TrimSpace(t.First("ALBUM")))
		key := filepath.Dir(r.Path) + "\x00" + album
		if id := ReleaseKey(t); id != "" {
			key = id
		}
		g := groups[key]
		if g == nil {
			g = &release{discs: map[int]*disc{}}
			groups[key] = g
		}
		refs[i] = g
		name := fold(strings.TrimSpace(t.First("ARTIST")))
		albumArtist := fold(strings.TrimSpace(strings.Join(t["ALBUMARTIST"], " / ")))
		compilation := fold(strings.TrimSpace(t.First("COMPILATION")))
		if album == "" || name == "" || len(t["ARTIST"]) != 1 || jointCredit.MatchString(name) || g.artist != "" && g.artist != name ||
			albumArtist != "" && name != albumArtist || compilation != "" && compilation != "0" && compilation != "false" && compilation != "no" || t.ConflictingMetadata() {
			g.warning = "合辑、合作或署名不一致，请核对专辑艺术家"
		}
		g.artist = name
		discNo, discTotal, ok := trackPair(t.First("DISCNUMBER"), t.First("DISCTOTAL"))
		if t.First("DISCNUMBER") == "" && t.First("DISCTOTAL") == "" {
			discNo, discTotal, ok = 1, 1, true
		}
		if !ok || discTotal > 0 && g.totalDiscs > 0 && discTotal != g.totalDiscs {
			if g.warning == "" {
				g.warning = "碟号或总碟数不一致，请核对专辑艺术家"
			}
		}
		g.totalDiscs = max(g.totalDiscs, discTotal)
		g.highest = max(g.highest, discNo)
		d := g.discs[discNo]
		if d == nil {
			d = &disc{numbers: map[int]bool{}}
			g.discs[discNo] = d
		}
		n, total, ok := Ordinal(t.First("TRACKNUMBER"), t.First("TRACKTOTAL"), true)
		if !ok || d.numbers[n] || total > 0 && d.total > 0 && d.total != total {
			if g.warning == "" {
				g.warning = "音轨号缺失、重复或与总轨数不符，请核对专辑艺术家"
			}
		}
		d.total = max(d.total, total)
		d.highest = max(d.highest, n)
		d.numbers[n] = true
	}
	for _, g := range groups {
		if g.warning != "" {
			continue
		}
		if len(g.discs) != max(1, g.totalDiscs) || g.highest != len(g.discs) {
			g.warning = "无法确认选中全部碟片，请核对专辑艺术家"
			continue
		}
		for _, d := range g.discs {
			if len(d.numbers) != d.total || lastCount(d.highest, d.numbers) != d.total {
				g.warning = "无法确认选中整碟，请核对专辑艺术家"
				break
			}
		}
	}
	out := make([]string, len(files))
	for i, g := range refs {
		out[i] = g.warning
	}
	return out
}
