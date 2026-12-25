package library

import (
	"context"
	"errors"
	"meikotag/internal/lyrics"
	"meikotag/internal/media"
	"meikotag/internal/playlist"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func folderImage(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif":
		switch strings.ToLower(stemOf(name)) {
		case "cover", "folder", "album", "front", "back", "disc", "booklet":
			return true
		}
	}
	return false
}

func archiveAttachments(ctx context.Context, root string, plans []RenamePlan, rows []ArchiveImpact, dirs map[string][]int, lists listPaths, claimed map[string]int, parents map[string]error, shared map[string][]string) error {
	total := 0
	for dir, indexes := range dirs {
		byName := map[string][]int{}
		for _, i := range indexes {
			eachAudioName(plans[i].From, func(k string) { byName[k] = append(byName[k], i) })
		}
		// Count ambiguous lyric bases against unselected audio too.
		owners := map[string]int{}
		var pictures []string
		var pairs []pairing
		err := readNames(ctx, dir, func(e os.DirEntry) error {
			name := e.Name()
			if e.IsDir() {
				return nil
			}
			path := filepath.Join(dir, name)
			if e.Type().IsRegular() && playlist.Supported(name) {
				return lists.add(path)
			}
			if folderImage(name) {
				if len(pictures) >= 64 {
					return errors.New("单目录中的共享图片超过 64 张，请先核对")
				}
				pictures = append(pictures, path)
				return nil
			}
			bases := lyrics.SidecarBases(name)
			for _, base := range bases {
				for _, i := range byName[lyricBaseKey(base)] {
					suffix := lyricSuffix(plans[i].From, name, base, bases)
					if suffix == "" {
						continue
					}
					if !e.Type().IsRegular() {
						rows[i].issue("歌词不是普通文件 · " + path)
						continue
					}
					for _, key := range bases {
						owners[lyricBaseKey(key)] = 0
					}
					total++
					if total > 50000 {
						return errors.New("附件超过 50,000 条，请分批核对")
					}
					pairs = append(pairs, pairing{index: i, suffix: suffix, oldBases: bases, path: path})
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		slices.Sort(pictures)
		shared[dir] = pictures
		for _, i := range indexes {
			for _, pic := range pictures {
				rows[i].note("共享图片 · " + pic + " → " + filepath.Join(filepath.Dir(plans[i].To), filepath.Base(pic)))
			}
		}
		if len(pairs) == 0 {
			continue
		}
		if err := readNames(ctx, dir, func(entry os.DirEntry) error {
			if !entry.IsDir() && media.Supported(entry.Name()) {
				eachAudioName(entry.Name(), func(k string) {
					if _, ok := owners[k]; ok {
						owners[k]++
					}
				})
			}
			return nil
		}); err != nil {
			return err
		}
		for _, p := range pairs {
			row := &rows[p.index]
			if !p.soleOwner(plans[p.index].From, owners) {
				row.issue("多首音频共用歌词 · " + p.path)
			}
			target := stemOf(plans[p.index].To) + p.suffix
			row.note("外置歌词 · " + p.path + " → " + target)
			plans[p.index].Lyrics = append(plans[p.index].Lyrics, LyricMove{From: p.path, To: target})
			if row.To == "" || archiveParent(root, target, parents) != nil {
				continue
			}
			if pathKey(p.path) != pathKey(target) {
				if e := checkDestination(target); e != nil {
					row.issue(e.Error())
				}
			}
			key := pathKey(target)
			if prev, ok := claimed[key]; ok {
				rows[prev].issue("附件目标重名 · " + target)
				row.issue("附件目标重名 · " + target)
			} else {
				claimed[key] = p.index
			}
		}
	}
	return nil
}
