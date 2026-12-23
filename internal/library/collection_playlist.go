package library

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"meikotag/internal/media"
	"meikotag/internal/playlist"
)

func PlaylistExtensions() []string { return playlist.Extensions() }

type UpgradePair struct{ Old, New media.Summary }

type PlaylistCopy struct {
	Output  string
	Entries int
	source  *listSnapshot
	raw     []byte
	matched []UpgradePair
}

func PlanPlaylistCopy(ctx context.Context, path string, pairs []UpgradePair) (*PlaylistCopy, error) {
	source, raw, err := readList(path)
	if err != nil {
		return nil, err
	}
	index := make(map[string]int64, len(pairs))
	for i, p := range pairs {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		key := pathKey(filepath.Clean(p.Old.Path))
		if _, ok := index[key]; ok || !filepath.IsAbs(p.New.Path) || strings.ContainsAny(p.New.Path, "\r\n") {
			return nil, errors.New("歌单目标不唯一或路径无效")
		}
		index[key] = int64(i + 1)
	}
	data, counts, err := playlist.Rewrite(ctx, path, raw, func(old string) (string, int64) {
		if i := index[pathKey(old)]; i > 0 {
			return pairs[i-1].New.Path, i
		}
		return "", 0
	})
	if err != nil {
		return nil, err
	}
	if len(counts) == 0 {
		return nil, errors.New("这份歌单没有引用可靠配对中的旧文件")
	}
	ext := filepath.Ext(path)
	copy := &PlaylistCopy{source: source, raw: data, Output: strings.TrimSuffix(path, ext) + "-新版" + ext}
	for i, n := range counts {
		copy.Entries += n
		copy.matched = append(copy.matched, pairs[i-1])
	}
	return copy, nil
}

// Only publish a verified sibling. The original playlist and any pre-existing
// copy must survive cancellation, concurrent edits and name collisions.
func (p *PlaylistCopy) Export(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	file, err := prepareList(p.source, p.raw)
	if err != nil {
		return err
	}
	defer file.discard()
	for _, pair := range p.matched {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		for _, s := range []media.Summary{pair.Old, pair.New} {
			if stamp, e := media.FileStamp(s.Path); e != nil || s.Stamp != stamp {
				return media.ErrChanged
			}
		}
	}
	if err = verifyList(p.source.path, p.source.info, p.source.hash); err != nil {
		return err
	}
	if err = verifyList(file.temp, file.info, file.digest); err != nil {
		return err
	}
	var journal renameJournal
	if err = journal.move(ctx, file.temp, p.Output, file.info); err != nil {
		return errors.Join(err, journal.rollback())
	}
	return nil
}
