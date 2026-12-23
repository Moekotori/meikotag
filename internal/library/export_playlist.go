package library

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"iter"
	"os"
	"path/filepath"
	"strings"

	"meikotag/internal/media"
	"meikotag/internal/playlist"
)

// ExportPlaylist consumes the frozen displayed order, not database order.
// It does not hold a cursor open while reading filesystem attributes.
func (s *Store) ExportPlaylist(ctx context.Context, path string, ids iter.Seq[int64], expected int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".m3u8") || expected < 1 {
		return errors.New("请指定新的 M3U8 歌单并选择曲目")
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		if err != nil {
			return err
		}
		return errors.New("目标歌单已存在，请另选文件名")
	}
	dir := filepath.Dir(path)
	var buf bytes.Buffer
	buf.WriteString("#EXTM3U\n")
	count := 0
	page := make([]int64, 0, 256)
	flush := func() error {
		if len(page) == 0 {
			return nil
		}
		entries, err := s.recheckPage(ctx, page)
		if err != nil {
			return err
		}
		for _, id := range page {
			if err := ctx.Err(); err != nil {
				return err
			}
			t, ok := entries[id]
			if !ok {
				return errors.New("曲目已移出曲库，请重新选择")
			}
			entry, err := playlist.RelativeEntry(dir, t.path)
			if err != nil {
				return fmt.Errorf("%s · %w", filepath.Base(t.path), err)
			}
			if st, e := media.FileStamp(t.path); e != nil || t.stamp.Modified >= 0 && t.stamp != st {
				return fmt.Errorf("%s · %w", filepath.Base(t.path), media.ErrChanged)
			}
			if buf.Len()+len(entry)+1 > playlist.MaxBytes {
				return errors.New("歌单超过 16 MiB，请分批导出")
			}
			buf.WriteString(entry)
			buf.WriteByte('\n')
			count++
		}
		page = page[:0]
		return nil
	}
	for id := range ids {
		page = append(page, id)
		if len(page) == cap(page) {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if err := flush(); err != nil {
		return err
	}
	if count != expected {
		return errors.New("选区曲目数量已改变，请重新导出")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	temp, err := prepareList(&listSnapshot{path: path}, buf.Bytes())
	if err != nil {
		return err
	}
	defer temp.discard()
	if err = verifyList(temp.temp, temp.info, temp.digest); err != nil {
		return err
	}
	var journal renameJournal
	if err = journal.move(ctx, temp.temp, path, temp.info); err != nil {
		return errors.Join(err, journal.rollback())
	}
	return nil
}
