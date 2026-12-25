package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode/utf16"

	"meikotag/internal/lyrics"
	"meikotag/internal/media"
	"meikotag/internal/playlist"
)

type RenameRequest struct {
	Track media.Summary
	To    string
}

type LyricMove struct {
	From, To string
	info     os.FileInfo
}

type PlaylistChange struct {
	Path    string
	Entries int
	source  *listSnapshot
}

func pathKey(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}
func stemOf(name string) string { return strings.TrimSuffix(name, filepath.Ext(name)) }

func (s *Store) PlanRename(ctx context.Context, t media.Summary, to string) (RenamePlan, error) {
	plans, err := s.PlanRenames(ctx, []RenameRequest{{Track: t, To: to}}, "")
	if err != nil {
		return RenamePlan{}, err
	}
	return plans[0], plans[0].Err
}

// PlanRenames shares directory scans across the whole selection.
// A playlist shared by many tracks is parsed once and has one content stamp.
func (s *Store) PlanRenames(ctx context.Context, requests []RenameRequest, extraDir string) ([]RenamePlan, error) {
	return s.planRenames(ctx, requests, extraDir, nil, nil)
}

func (s *Store) planRenames(ctx context.Context, requests []RenameRequest, extraDir string, preview []RenamePlan, stage func(*listSnapshot, []byte) error) ([]RenamePlan, error) {
	plans := make([]RenamePlan, len(requests))
	byDir := map[string][]int{}
	dests := map[string]int{}
	for i, req := range requests {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p, err := s.planAudio(ctx, req.Track, req.To)
		p.Err, p.extraDir = err, extraDir
		plans[i] = p
		if err != nil {
			continue
		}
		k := pathKey(req.To)
		if previous, ok := dests[k]; ok {
			conflict := errors.New("多个文件将使用相同名称")
			plans[previous].Err, plans[i].Err = conflict, conflict
			continue
		}
		dests[k] = i
		dir := filepath.Dir(p.From)
		byDir[dir] = append(byDir[dir], i)
	}
	lists := make(listPaths)
	for dir, ids := range byDir {
		if err := findLyrics(ctx, dir, plans, ids, lists); err != nil {
			return nil, err
		}
	}
	if err := lists.discover(ctx, byDir, extraDir); err != nil {
		return nil, err
	}
	// A selected song can be referenced by a playlist next to another
	// song which the user has since unchecked. Keep that scope at commit.
	for _, p := range preview {
		for _, link := range p.Playlists {
			if link.source != nil {
				lists[pathKey(link.source.path)] = link.source.path
			}
		}
	}
	if err := lists.match(ctx, plans, stage); err != nil {
		return nil, err
	}
	return plans, nil
}

// readNames avoids sorting or retaining the contents of a large directory.
func readNames(ctx context.Context, dir string, visit func(os.DirEntry) error) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("无法核对目录 %s", dir)
	}
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	for {
		if err = ctx.Err(); err != nil {
			return err
		}
		group, e := f.ReadDir(256)
		for _, entry := range group {
			if !ignoredName(entry.Name()) && !desktopMetadata(entry) {
				if err = visit(entry); err != nil {
					return err
				}
			}
		}
		if errors.Is(e, io.EOF) {
			return nil
		}
		if e != nil {
			return e
		}
	}
}

// The stem belongs to the file system, while the optional audio extension
// in song.WAV.lrc is a format marker. Count both owners if only that differs.
func lyricBaseKey(name string) string {
	if runtime.GOOS == "windows" {
		return pathKey(name)
	}
	if media.Supported(name) {
		return pathKey(stemOf(name)) + strings.ToLower(filepath.Ext(name))
	}
	return pathKey(name)
}

func eachAudioName(path string, fn func(string)) {
	name := filepath.Base(path)
	fn(lyricBaseKey(name))
	fn(lyricBaseKey(stemOf(name)))
}

type pairing struct {
	index              int
	suffix             string
	oldBases, newBases []string
	path               string
}

// A recording can match the same lyric by both file name and stem. For
// "song.it.lrc" prefer "song.it" to the language-tag interpretation, but
// still check all possible owners before accepting the link.
func lyricSuffix(audio, name, base string, bases []string) string {
	file := filepath.Base(audio)
	if lyricBaseKey(base) == lyricBaseKey(file) {
		return name[len(stemOf(base)):]
	}
	for _, b := range bases {
		if lyricBaseKey(b) == lyricBaseKey(file) {
			return ""
		}
	}
	return name[len(base):]
}

func (p pairing) soleOwner(audio string, owners map[string]int) bool {
	file := filepath.Base(audio)
	stem := stemOf(file)
	found := false
	for _, base := range p.oldBases {
		count := owners[lyricBaseKey(base)]
		if lyricBaseKey(base) == lyricBaseKey(file) || lyricBaseKey(base) == lyricBaseKey(stem) {
			if count != 1 {
				return false
			}
			found = true
		} else if count != 0 {
			return false
		}
	}
	return found
}

// Recognize both "song.en.lrc" and "song.FLAC.en.lrc" without changing
// the spelling of any suffix. A same-stem sibling can also own a lyric;
// moving it would silently detach it from that other recording.
func findLyrics(ctx context.Context, dir string, plans []RenamePlan, ids []int, lists listPaths) error {
	from, to := map[string][]int{}, map[string][]int{}
	for _, i := range ids {
		if plans[i].Err != nil {
			continue
		}
		eachAudioName(plans[i].From, func(k string) { from[k] = append(from[k], i) })
		eachAudioName(plans[i].To, func(k string) { to[k] = append(to[k], i) })
	}
	var pairs []pairing
	owners := map[string]int{}
	err := readNames(ctx, dir, func(e os.DirEntry) error {
		name := e.Name()
		if playlist.Supported(name) && e.Type().IsRegular() {
			return lists.add(filepath.Join(dir, name))
		}
		bases := lyrics.SidecarBases(name)
		for _, base := range bases {
			k := lyricBaseKey(base)
			for _, i := range to[k] {
				plans[i].Err = fmt.Errorf("新名称已有关联歌词 · %s", name)
			}
			for _, i := range from[k] {
				if !e.Type().IsRegular() {
					plans[i].Err = fmt.Errorf("外置歌词不是普通文件 · %s", name)
					continue
				}
				suffix := lyricSuffix(plans[i].From, name, base, bases)
				if suffix == "" {
					continue
				}
				dest := stemOf(filepath.Base(plans[i].To)) + suffix
				if len(utf16.Encode([]rune(dest))) > 255 || !filepath.IsLocal(dest) || filepath.Base(dest) != dest {
					plans[i].Err = fmt.Errorf("外置歌词文件名无效或过长 · %s", name)
					continue
				}
				pair := pairing{i, suffix, bases, lyrics.SidecarBases(dest), filepath.Join(dir, name)}
				for _, v := range pair.oldBases {
					owners[lyricBaseKey(v)] = 0
				}
				for _, v := range pair.newBases {
					owners[lyricBaseKey(v)] = 0
				}
				if len(pairs) >= 50000 {
					return errors.New("外置歌词过多，请分批重命名")
				}
				pairs = append(pairs, pair)
			}
		}
		return nil
	})
	if err != nil || len(pairs) == 0 {
		return err
	}
	// Count only possible owners. Do not allocate a second music index
	// when a directory contains hundreds of thousands of audio files.
	err = readNames(ctx, dir, func(e os.DirEntry) error {
		if !e.IsDir() && media.Supported(e.Name()) {
			eachAudioName(e.Name(), func(k string) {
				if _, ok := owners[k]; ok {
					owners[k]++
				}
			})
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, pair := range pairs {
		p := &plans[pair.index]
		if p.Err != nil {
			continue
		}
		if !pair.soleOwner(p.From, owners) {
			p.Err = fmt.Errorf("多首音频共用同一份歌词 · %s", filepath.Base(pair.path))
			continue
		}
		target := stemOf(p.To) + pair.suffix
		for _, base := range pair.newBases {
			k := lyricBaseKey(base)
			other := owners[k]
			// Ignore the moving recording itself, but no other source.
			eachAudioName(p.From, func(v string) {
				if v == k {
					other--
				}
			})
			for _, j := range to[k] {
				if j != pair.index {
					other++
					plans[j].Err = fmt.Errorf("新名称将与其他歌曲共用歌词 · %s", filepath.Base(target))
				}
			}
			if other > 0 {
				p.Err = fmt.Errorf("新名称将与其他歌曲共用歌词 · %s", filepath.Base(target))
			}
		}
		if p.Err != nil {
			continue
		}
		if err := checkDestination(target); err != nil {
			p.Err = err
			continue
		}
		fi, err := renameIdentity(pair.path)
		if err != nil {
			p.Err = fmt.Errorf("无法核对外置歌词 · %s", filepath.Base(pair.path))
			continue
		}
		p.Lyrics = append(p.Lyrics, LyricMove{From: pair.path, To: target, info: fi})
	}
	for _, i := range ids {
		slices.SortFunc(plans[i].Lyrics, func(a, b LyricMove) int { return strings.Compare(a.From, b.From) })
	}
	return nil
}
