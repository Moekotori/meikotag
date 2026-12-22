package library

import (
	"context"
	"path/filepath"
	"testing"

	"meikotag/internal/media"
)

// Keep setup outside the timed paths and use cancellable queries, as in the UI.
func BenchmarkCatalog(b *testing.B) {
	s, err := Open(filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	const n = 32768
	_, err = s.db.Exec(`WITH RECURSIVE series(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM series WHERE i<?)
		INSERT INTO tracks(id,path,size,modified,title,artist,album,format,ms,lyrics,cover,rate,bits,kbps)
		SELECT i,printf('D:/Audio/%06d.flac',i),4000000,1000,'海岸 '||i,'歌手'||(i%32),
		       '专辑'||(i%800),'FLAC',185000+i%53,i%2,i%4>0,48000,24,960 FROM series`, n)
	if err != nil {
		b.Fatal(err)
	}
	if s.FTS() {
		if _, err = s.db.Exec(`INSERT INTO names(rowid,words) SELECT id,CASE WHEN id=7 THEN '海 岸 夜' ELSE '海 岸' END FROM tracks`); err != nil {
			b.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(b.Context())
	defer cancel()
	for _, tc := range []struct {
		name string
		q    Query
		want int
	}{
		{"All", Query{}, n},
		{"Missing", Query{Filter: "lyrics"}, n / 2},
		{"Artist", Query{Sort: "artist"}, n},
		{"Duration", Query{Sort: "duration"}, n},
		{"Broad", Query{Text: "海"}, n},
		{"Filtered", Query{Text: "海", Filter: "lyrics"}, n / 2},
		{"Narrow", Query{Text: "夜"}, 1},
	} {
		if tc.q.Text != "" && !s.FTS() {
			continue
		}
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				result, err := s.Query(ctx, tc.q)
				if err != nil || result.IDs.Len() != tc.want {
					b.Fatalf("got %d, want %d, err %v", result.IDs.Len(), tc.want, err)
				}
			}
		})
	}
	b.Run("Page96", func(b *testing.B) {
		ids := IDRange(129, 96, false).All()
		b.ReportAllocs()
		for b.Loop() {
			page, err := s.Page(ctx, ids)
			if err != nil || len(page) != len(ids) {
				b.Fatal(err, len(page))
			}
		}
	})
	b.Run("Select", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := s.Track(799); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkCatalogDocument(b *testing.B) {
	t := media.Summary{Path: "D:/音乐/夏の海/01 - 海岸线 (Instrumental).flac", Title: "海岸线 (Instrumental)", Artist: "夏の海 / 白い波", Album: "Ocean Drive", Format: "FLAC"}
	b.ReportAllocs()
	for b.Loop() {
		document(t)
	}
}
