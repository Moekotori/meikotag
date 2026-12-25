package organize

import (
	"context"
	"path/filepath"
	"strings"

	"meikotag/internal/match"
	"meikotag/internal/media"
)

// Song keeps only matching evidence. Never retain full records, artwork or
// lyric bodies in a library-wide report.
type Song struct {
	media.Summary
	match.EditionIDs
	ISRC                       string
	title, artist, album, base string
	disc, track                string
	conflict                   bool
}

type Finding struct {
	Kind, Note string
	Members    []int
}

func (s Song) Matches(r media.Record) bool {
	if s.Path != r.Path || s.Stamp != r.Stamp || different(s.FileKey, r.FileKey) || s.Title != r.Title || s.Album != r.Album || s.Artist != r.Artist {
		return false
	}
	now := Identify(r.Summary, r.Tags)
	return s.EditionIDs == now.EditionIDs && s.ISRC == now.ISRC && s.conflict == now.conflict && s.disc == now.disc && s.track == now.track
}

func Identify(s media.Summary, t media.Tags) Song {
	q := match.FromTrack(media.Record{Summary: s, Tags: t})
	v := Song{
		Summary: s, title: compact(q.Title), artist: compact(q.Artist), album: compact(q.Album),
		ISRC: compact(q.ISRC), EditionIDs: q.IDs,
		disc: number(t.First("DISCNUMBER")), track: number(t.First("TRACKNUMBER")),
		conflict: t.HasIDConflict() || len(t["ISRC"]) > 1,
	}
	v.Recording, v.Release = fold(v.Recording), fold(v.Release)
	v.base = v.title
	if title := match.VersionBase(q.Title); title != q.Title {
		if base := compact(title); base != "" {
			v.base = base
		}
	}
	return v
}

const (
	FileCopies   = "文件相同"
	AudioCopies  = "音频区相同"
	LikelyCopies = "疑似同录音"
	Editions     = "不同版本"
	Releases     = "不同发行"
	Reliable     = "可靠配对"
	Verify       = "待核对"
	Unpaired     = "未配对"
)

func different(a, b string) bool { return a != "" && b != "" && a != b }
func identical(a, b string) bool { return a != "" && a == b }
func delta(a, b Song) int64      { return max(a.Millis, b.Millis) - min(a.Millis, b.Millis) }
func mismatch(a, b Song) string {
	switch {
	case a.conflict || b.conflict:
		return "文件内的标识冲突"
	case different(a.Recording, b.Recording) || different(a.ISRC, b.ISRC):
		return "录音标识不同"
	case a.title != b.title && match.VersionConflict(a.DisplayTitle(), b.DisplayTitle()) || a.album != b.album && match.VersionConflict(a.Album, b.Album):
		return "现场、混音、伴奏或其他版本不同"
	case a.Millis > 0 && b.Millis > 0 && delta(a, b) > 3000:
		return "时长相差超过 3 秒"
	}
	return ""
}

// A track may have several independent keys. Prefer the strongest evidence
// for each pair; a large bucket gets a representative, never an N² expansion.
func Duplicates(ctx context.Context, songs []Song, digests []media.ContentID) ([]Finding, error) {
	files, payload := map[[32]byte]int{}, map[[32]byte]int{}
	keys := map[string]int{}
	var out []Finding
	for i, b := range songs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		best := -1
		kind, why := "", ""
		if i < len(digests) {
			d := digests[i]
			if d.File != [32]byte{} {
				if j, ok := files[d.File]; ok {
					best, kind, why = j, FileCopies, "整份文件的 SHA-256 相同"
				} else {
					files[d.File] = i
				}
			}
			if d.Payload != [32]byte{} {
				if j, ok := payload[d.Payload]; !ok {
					payload[d.Payload] = i
				} else if best < 0 {
					best, kind, why = j, AudioCopies, "编码音频区一致，文件内容有差异"
				}
			}
		}
		for n, key := range []string{b.Recording, b.ISRC, b.title, b.base} {
			if key == "" {
				continue
			}
			if n >= 2 {
				if b.artist == "" {
					continue
				}
				key = b.artist + "\x00" + key
			}
			key = string(rune('a'+n)) + key
			j, ok := keys[key]
			if !ok {
				keys[key] = i
				continue
			}
			if best >= 0 {
				continue
			}
			a := songs[j]
			best = j
			switch {
			case mismatch(a, b) != "":
				kind, why = Editions, mismatch(a, b)
			case a.EditionIDs.Conflict(b.EditionIDs, false) != "" || different(a.album, b.album):
				kind, why = Releases, "专辑或发行标识不同，建议分别保留"
			case n < 2:
				kind, why = LikelyCopies, "录音标识相同，仍需核对音源"
			case a.Millis <= 0 || b.Millis <= 0 || delta(a, b) > 1500:
				kind, why = Verify, "同名同艺人，时长证据不足"
			default:
				kind, why = LikelyCopies, "同名同艺人，时长相差不超过 1.5 秒"
			}
		}
		if best >= 0 {
			if identical(b.FileKey, songs[best].FileKey) {
				why = "同一文件身份，可能是硬链接"
			}
			out = append(out, Finding{kind, why, []int{best, i}})
		}
	}
	return out, nil
}

func (s Song) releaseUnknown(b Song) bool {
	pinned := s.Release != "" || b.Release != "" || s.Discogs != "" || b.Discogs != "" || s.Track != "" || b.Track != "" || s.Group != "" || b.Group != ""
	return pinned && !identical(s.Release, b.Release) && !identical(s.Discogs, b.Discogs) && !(s.Track != "" && strings.EqualFold(s.Track, b.Track))
}

func (s Song) matchingKeys() [5]string {
	var keys [5]string
	if s.Recording != "" {
		keys[0] = "r" + s.Recording
	}
	if s.ISRC != "" {
		keys[1] = "i" + s.ISRC
	}
	if s.title != "" && s.artist != "" {
		keys[2] = "a" + s.artist + "\x00" + s.title
	}
	if s.base != "" {
		keys[3] = "t" + s.base
	}
	if s.album != "" && s.track != "" {
		keys[4] = "d" + s.album + "\x00" + s.track
	}
	return keys
}

// Rank evidence locally and require a unique best match in both directions.
// Common names must not multiply the size of the collection.
func Transfers(ctx context.Context, songs []Song, targets int) ([]Finding, error) {
	index := map[string][]int{}
	const limit = 48
	for i := targets; i < len(songs); i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, k := range songs[i].matchingKeys() {
			if k != "" && len(index[k]) <= limit {
				index[k] = append(index[k], i)
			}
		}
	}
	left, right := make([]choice, targets), make([]choice, len(songs)-targets)
	seen := make([]int, len(right))
	crowded := make([]bool, targets)
	for i, a := range songs[:targets] {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, k := range a.matchingKeys() {
			if k == "" {
				continue
			}
			if len(index[k]) > limit {
				crowded[i] = true
				continue
			}
			for _, j := range index[k] {
				if seen[j-targets] == i+1 {
					continue
				}
				seen[j-targets] = i + 1
				b := songs[j]
				if media.SamePath(filepath.Clean(a.Path), filepath.Clean(b.Path)) || identical(a.FileKey, b.FileKey) {
					continue
				}
				both := identical(a.Recording, b.Recording) || identical(a.ISRC, b.ISRC)
				if !both && different(a.artist, b.artist) {
					continue
				}
				score, why := 1, "需核对曲名与署名"
				if identical(a.track, b.track) && !different(a.disc, b.disc) {
					score += 10
				}
				if identical(a.title, b.title) {
					score += 15
				}
				if identical(a.artist, b.artist) {
					score += 25
					why = "曲名与艺人"
				}
				if identical(a.album, b.album) {
					score += 8
				}
				if identical(a.Release, b.Release) {
					score += 12
				}
				if a.Millis > 0 && b.Millis > 0 && delta(a, b) <= 1500 {
					score += 20
				}
				if both {
					score += 80
					why = "录音标识"
				}
				left[i].consider(j, score, why)
				right[j-targets].consider(i, score, why)
			}
		}
	}
	out := make([]Finding, 0, targets)
	for i, c := range left {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if c.score == 0 {
			note := "未找到对应的旧文件"
			if crowded[i] {
				note = "同名候选过多，请缩小旧目录"
			}
			out = append(out, Finding{Unpaired, note, []int{i}})
			continue
		}
		a, b, rev := songs[i], songs[c.index], right[c.index-targets]
		kind, why := Reliable, c.reason+"、时长一致"
		switch {
		case mismatch(a, b) != "":
			kind, why = Editions, mismatch(a, b)
		case c.score-c.second < 8 || rev.index != i || rev.score-rev.second < 8:
			kind, why = Verify, "候选不唯一，请逐首确认"
		case a.EditionIDs.Conflict(b.EditionIDs, false) != "" || different(a.album, b.album):
			kind, why = Releases, "发行版本不同，核对专辑和曲序"
		case a.releaseUnknown(b):
			kind, why = Verify, "无法核对双方的发行标识，请逐首确认"
		case different(a.disc, b.disc) || different(a.track, b.track):
			kind, why = Verify, "碟号或轨号不一致，请核对"
		case a.Title == "" || b.Title == "" || !identical(a.title, b.title) || !identical(a.artist, b.artist):
			kind, why = Verify, "文件名推断或署名、曲名不一致"
		case a.Millis <= 0 || b.Millis <= 0 || delta(a, b) > 500:
			kind, why = Verify, "时长未知或相差超过 0.5 秒，核对歌词时间"
		case !identical(a.album, b.album) && !identical(a.Recording, b.Recording) && !identical(a.ISRC, b.ISRC):
			kind, why = Verify, "缺少共同专辑或录音标识"
		}
		out = append(out, Finding{kind, why, []int{i, c.index}})
	}
	return out, nil
}
