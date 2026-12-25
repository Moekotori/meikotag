package uiapp

import (
	"context"
	"errors"
	"meikotag/internal/boundedfile"
	"meikotag/internal/charset"
	"meikotag/internal/library"
	"meikotag/internal/media"
)

func readCatalogText(ctx context.Context, path string) (string, error) {
	b, e := boundedfile.Read(ctx, path, 4<<20)
	if e != nil {
		return "", e
	}
	b, _, e = charset.Decode(b, "", 4<<20)
	if e != nil {
		return "", e
	}
	return string(b), nil
}

// readMatchFiles keeps immutable text snapshots. A final preview always
// reopens the selected files and checks the actual draft revisions.
func (src fieldSource) readMatchFiles(ctx context.Context, set trackSet, folder string, all bool) ([]media.Record, []string, int, error) {
	if all || folder != "" {
		v, err := src.db.Query(ctx, library.Query{Filter: "all"})
		if err != nil {
			return nil, nil, 0, err
		}
		set = trackSet{v.IDs.Len(), v.IDs.Range(0, v.IDs.Len())}
	}
	var files []media.Record
	var skipped []string
	budget := previewLimit / 2
	visit := func(t media.Summary, tags media.Tags, err error) error {
		if err != nil {
			if len(skipped) < 500 {
				skipped = append(skipped, t.Path+" · "+err.Error())
			}
			return nil
		}
		// Match metadata needs neither cover bytes nor lyric text.
		v := media.Tags{}
		for k, values := range tags {
			if !media.IsLyrics(k) {
				v[k] = values
			}
		}
		budget -= previewTagBytes(v) + len(v)*72 + len(t.Path) + len(t.Album) + len(t.Artist) + len(t.Title) + 1500
		if budget < 0 {
			return errors.New("校对范围超过内存预算，请按目录分批选择")
		}
		files = append(files, media.Record{Summary: t, Tags: v})
		return nil
	}
	read := func(ids []int64) error {
		if folder != "" {
			page, err := src.db.Page(ctx, ids)
			if err != nil {
				return err
			}
			filtered := ids[:0]
			for _, id := range ids {
				if t, ok := page[id]; ok && within(folder, t.Path) {
					filtered = append(filtered, id)
				}
			}
			ids = filtered
		}
		return src.walk(ctx, library.IndexedIDs(ids), true, visit)
	}
	buf := make([]int64, 0, 128)
	for id := range set.ids {
		buf = append(buf, id)
		if len(buf) == cap(buf) {
			if e := read(buf); e != nil {
				return nil, nil, 0, e
			}
			buf = buf[:0]
		}
	}
	if e := read(buf); e != nil {
		return nil, nil, 0, e
	}
	if len(files) == 0 {
		if len(skipped) > 0 {
			return nil, nil, 0, errors.New(skipped[0])
		}
		return nil, nil, 0, errors.New("范围内没有已入库的歌曲，请先添加音乐文件夹")
	}
	return files, skipped, budget, ctx.Err()
}
