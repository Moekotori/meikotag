package library

import (
	"math"
	"slices"
	"testing"

	"meikotag/internal/media"
)

func TestQueryPageIdentities(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	if _, err := s.db.Exec(`INSERT INTO tracks(id,path,size,modified,title,artist,album,format,ms,lyrics,cover) VALUES
		(1,'A',11,12,'first','one','a','FLAC',1,1,0),
		(2,'B',21,22,'second','two','b','WAV',2,0,0),
		(3,'C',31,32,'third','three','c','OGG',3,0,1),
		(4,'D',41,42,'fourth','four','d','MP3',4,1,1),
		(?,'E',51,-1,'last','','','',5,0,0)`, int64(math.MaxInt64)); err != nil {
		t.Fatal(err)
	}
	for _, ids := range [][]int64{{1, 2, 3}, {4, 3, 2, 1}, {1, 1, 3}, {4, 2, 3, 1}, {1, 6, math.MaxInt64}, {math.MaxInt64, 1, 2}, {4}} {
		page, err := s.Page(ctx, ids)
		if err != nil {
			t.Fatal(err)
		}
		checks, err := s.recheckPage(ctx, ids)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []int64{1, 2, 3, 4, math.MaxInt64} {
			full, err := s.Track(id)
			row, exists := page[id]
			check, listed := checks[id]
			if err != nil || exists != slices.Contains(ids, id) || listed != exists || exists && (row != full || check.path != full.Path || check.stamp != full.Stamp || !check.listed) {
				t.Fatalf("ids %v, id %d: %+v %+v %v", ids, id, row, check, err)
			}
		}
	}
}

func TestPackedOrders(t *testing.T) {
	s := newStore(t)
	const n = 8193
	const base = int64(math.MaxInt64) - n
	_, err := s.db.Exec(`WITH RECURSIVE series(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM series WHERE i<?)
		INSERT INTO tracks(id,path,size,modified,title,artist,album,format,ms,lyrics,cover)
		SELECT ?+i,i||'.wav',100,1,CASE WHEN i IN (3,12,8193) THEN '夜' ELSE '海' END,
		'Artist'||(i%8),'晨','WAV',i%17,i%2,1 FROM series`, n, base)
	if err != nil {
		t.Fatal(err)
	}
	if s.FTS() {
		if _, err = s.db.Exec("INSERT INTO names(rowid,words) SELECT id,title FROM tracks"); err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	for _, desc := range []bool{false, true} {
		for key, col := range map[string]string{"artist": "artist COLLATE NOCASE", "duration": "ms", "title": titleOrder} {
			sqlText := "SELECT id FROM tracks ORDER BY " + col
			if desc {
				sqlText += " DESC"
			}
			rows, err := s.db.QueryContext(ctx, sqlText)
			if err != nil {
				t.Fatal(err)
			}
			var expected []int64
			for rows.Next() {
				var id int64
				if err := rows.Scan(&id); err != nil {
					t.Fatal(err)
				}
				expected = append(expected, id)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			rows.Close()
			got, err := s.Query(ctx, Query{Sort: key, Desc: desc})
			if err != nil || len(expected) != n || !slices.Equal(got.IDs.All(), expected) {
				t.Fatal(key, desc, got.IDs.Len(), err)
			}
		}
		for _, word := range []string{"夜", "海", "空"} {
			var expected []int64
			for i := 1; i <= n; i++ {
				if isNight := i == 3 || i == 12 || i == 8193; word == "夜" && isNight || word == "海" && !isNight {
					expected = append(expected, base+int64(i))
				}
			}
			if desc {
				slices.Reverse(expected)
			}
			got, err := s.Query(ctx, Query{Text: word, Desc: desc})
			if err != nil || !slices.Equal(got.IDs.All(), expected) {
				t.Fatal(word, desc, got.IDs.Len(), err)
			}
		}
	}
}

func TestCatalogDocumentBoundaries(t *testing.T) {
	r := media.Summary{Path: "D:/folder/ＡＢ.flac", Title: "空 ！", Artist: "A/B", Album: "", Format: "FLAC"}
	if got := document(r); got != "空 xfieldx a b xfieldx  xfieldx f l a c xfieldx a b" {
		t.Fatal(got)
	}
}
