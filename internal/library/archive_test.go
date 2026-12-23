package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArchiveReadOnlyImpact(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	src, dest := t.TempDir(), t.TempDir()
	a := renameTrack(t, s, src, "a.wav", "x.wav")
	b := renameTrack(t, s, src, "b.wav", "y.wav")
	putRenameFile(t, filepath.Join(src, "a.zh.lrc"), "text")
	putRenameFile(t, filepath.Join(src, "a.wav.word.yrc.gz"), "compressed")
	putRenameFile(t, filepath.Join(src, "folder.jpg"), "cover")
	putRenameFile(t, backupOf(a.Track.Path), "backup")
	putRenameFile(t, filepath.Join(src, "list.m3u8"), "#EXTM3U\na.wav\na.wav\nb.wav\n")
	if _, e := s.db.Exec("INSERT INTO echo_links(track_id,source,echo_id,raw_path,batch) VALUES(?,?,?,?,?)", a.Track.ID, "test", "E-1", a.Track.Path, 1); e != nil {
		t.Fatal(e)
	}
	to := filepath.Join(dest, "album", "a.wav")
	rows, err := s.InspectArchive(ctx, dest, "", []ArchiveTarget{{Track: a.Track, To: to, Draft: true}, {Track: b.Track, To: to}})
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	all := strings.Join(rows[0].Issues, " ") + strings.Join(rows[0].Notes, " ")
	for _, v := range []string{"歌词", "a.zh.lrc", "a.wav.word.yrc.gz", "共享图片", "备份", "引用 2 处", "重名", "ECHO", "E-1", "草稿"} {
		if !strings.Contains(all, v) {
			t.Fatal(v, all)
		}
	}
	if !strings.Contains(strings.Join(rows[1].Issues, " "), "重名") {
		t.Fatal(rows[1])
	}
	if files, e := os.ReadDir(dest); e != nil || len(files) != 0 {
		t.Fatal(files, e)
	}
	assertRenameFile(t, filepath.Join(src, "a.zh.lrc"), "text")
	assertRenameFile(t, filepath.Join(src, "list.m3u8"), "#EXTM3U\na.wav\na.wav\nb.wav\n")
	assertRenameFile(t, a.Track.Path, "audio a.wav")
}
