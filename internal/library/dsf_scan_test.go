package library

import (
	"encoding/binary"
	"path/filepath"
	"testing"

	"meikotag/internal/media"
)

func TestDSFScanClassification(t *testing.T) {
	ctx, dir, s := t.Context(), t.TempDir(), newStore(t)
	le := binary.LittleEndian
	dsd := le.AppendUint64([]byte("DSD "), 28)
	dsd = append(dsd, make([]byte, 16)...)
	dsd = le.AppendUint64(append(dsd, "fmt "...), 52)
	for _, n := range []uint32{1, 0, 2, 2, 2822400, 1, 32768, 0, 4096, 0} {
		dsd = le.AppendUint32(dsd, n)
	}
	dsd = le.AppendUint64(append(dsd, "data"...), 8204)
	dsd = append(dsd, make([]byte, 8192)...)
	le.PutUint64(dsd[12:], uint64(len(dsd)))
	native, game := filepath.Join(dir, "album.dsf"), filepath.Join(dir, "theme.dsf")
	putRenameFile(t, native, string(dsd))
	putRenameFile(t, game, "PSF\x12\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00[TAG]_lib=base.dsflib\ntitle=Theme\n")
	var ids []int64
	for _, path := range []string{native, game} {
		_, r, e := s.OpenForEdit(ctx, []string{path}, nil)
		if e != nil || r == nil || r.ExternalTags() || r.SoundProgram() != (path == game) {
			t.Fatal(path, e)
		}
		ids = append(ids, r.ID)
		if path == game {
			if _, _, e = media.Save(ctx, *r, media.Patch{Tags: media.Tags{"TITLE": {"Updated"}}}, true); e != nil {
				t.Fatal(e)
			}
		}
	}
	for _, listed := range []bool{false, true} {
		var p Progress
		var e error
		if listed {
			p, e = s.Recheck(ctx, ids, nil)
		} else {
			p, e = s.Scan(ctx, []string{dir}, nil)
		}
		if e != nil || p.Skipped != 1 || p.Stored != 1 || p.Failed != 0 {
			t.Fatal(listed, p, e)
		}
	}
	var title string
	if e := s.db.QueryRow("SELECT title FROM tracks WHERE path=?", game).Scan(&title); e != nil || title != "Updated" {
		t.Fatal(e, title)
	}
}
