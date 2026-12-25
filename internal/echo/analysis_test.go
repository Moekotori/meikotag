package echo

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"meikotag/internal/analysis"
)

func analysisFixture(t testing.TB, decode bool) (Source, *sql.DB, string) {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "测试 #1.wav")
	if decode {
		decoder, e := analysis.Decoder()
		if e != nil {
			t.Skip(e)
		}
		if out, err := exec.Command(decoder, "-v", "error", "-f", "lavfi", "-i", `aevalsrc=0.65*sin(2*PI*100*t)*exp(-35*mod(t\,0.5)):s=44100:d=12`, "-ac", "2", file).CombinedOutput(); err != nil {
			t.Fatalf("%s %v", out, err)
		}
	} else if err := os.WriteFile(file, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	src := Source{Path: filepath.Join(dir, "library.sqlite")}
	db, err := sql.Open("sqlite3", src.Path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	schema := `PRAGMA application_id=0x4543484f; CREATE TABLE tracks(id INTEGER PRIMARY KEY,path TEXT,title TEXT,artist TEXT,album TEXT,duration REAL,bpm REAL,library_hidden INTEGER DEFAULT 0,
 file_size INTEGER,modified_ms INTEGER,cue_hidden INTEGER DEFAULT 0,cue_file TEXT,cue_start REAL,cue_end REAL,tagged_integrated_lufs REAL);
 CREATE TABLE remote_tracks(track_id INTEGER PRIMARY KEY);
 CREATE TABLE track_tag_writes(path BLOB);
 CREATE TABLE liked_tracks(track_id INTEGER PRIMARY KEY);
 INSERT INTO liked_tracks VALUES(7);
 CREATE TABLE local_track_loudness(track_id INTEGER PRIMARY KEY,integrated_lufs REAL NOT NULL,peak REAL) STRICT;
 CREATE TABLE local_track_loudness_cache(track_id INTEGER PRIMARY KEY,file_bytes INTEGER,modified_seconds INTEGER,modified_nanos INTEGER,histogram TEXT) STRICT;`
	insert := "INSERT INTO tracks(id,path,file_size,modified_ms) VALUES(7,?,?,?)"
	if _, err = db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(insert, file, info.Size(), info.ModTime().Round(time.Millisecond).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	return src, db, file
}

func TestAnalysisRoundTrip(t *testing.T) {
	src, db, file := analysisFixture(t, true)
	ctx := t.Context()
	scope := Scope{Kind: "liked"}
	fields := AnalysisOptions{BPM: true, Loudness: true}
	p, e := Analyze(ctx, src, scope, fields, nil, nil)
	if e != nil || p.BPM != 1 || p.Loudness != 1 {
		t.Fatalf("%+v %v", p, e)
	}
	var bpm, lufs, peak float64
	var valid bool
	q := `SELECT bpm,integrated_lufs,peak,json_array_length(histogram,'$.loudness')>0 AND file_bytes=file_size FROM tracks JOIN local_track_loudness ON track_id=id JOIN local_track_loudness_cache USING(track_id)`
	if err := db.QueryRow(q).Scan(&bpm, &lufs, &peak, &valid); err != nil || !valid || math.Abs(bpm-120) > .1 || lufs >= -5 || lufs < -35 || peak <= .1 || peak > 1 {
		t.Fatal(err, bpm, lufs, peak, valid)
	}
	decoder, _ := analysis.Decoder()
	standalone, err := analysis.Measure(ctx, decoder, file, false, true)
	if err != nil || standalone.Loudness == nil || standalone.Loudness.Integrated != lufs || standalone.Loudness.Peak != peak {
		t.Fatal("combined analysis changed loudness", err, lufs, peak)
	}
	c, err := Open(src)
	if err != nil {
		t.Fatal(err)
	}
	d, e := c.Details(ctx, Ref{Source: src.Path, ID: "7", RawPath: file})
	c.Close()
	if e != nil || d.Tags.First("BPM") != "120" || d.Loudness == "" {
		t.Fatal(d, e)
	}
	p, e = Analyze(ctx, src, scope, fields, nil, nil)
	if e != nil || p.Skipped != 1 {
		t.Fatal(p, e)
	}
}

func TestAnalysisFields(t *testing.T) {
	for _, fields := range []AnalysisOptions{{BPM: true}, {Loudness: true}} {
		name := "BPM"
		if fields.Loudness {
			name = "loudness"
		}
		t.Run(name, func(t *testing.T) {
			src, db, file := analysisFixture(t, false)
			ctx := t.Context()
			a, err := newAnalyzer(src, Scope{Kind: "liked"}, fields)
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			calls := 0
			a.measure = func(_ context.Context, path string, track target) (analysis.Result, error) {
				calls++
				if path != file || track.bpm != fields.BPM || track.loud != fields.Loudness {
					t.Fatal("unexpected decode", path, track.bpm, track.loud)
				}
				// Even a decoder returning both must not write an unrequested field.
				return analysis.Result{BPM: 124, Confidence: .95, Loudness: &analysis.Loudness{Integrated: -14, Peak: .8}}, nil
			}
			for pass := range 2 {
				item, err := a.lookup(ctx, a.db, "7")
				if err != nil {
					t.Fatal(err)
				}
				bpm, loud, uncertain, err := a.one(ctx, item)
				if err != nil || uncertain || bpm != (pass == 0 && fields.BPM) || loud != (pass == 0 && fields.Loudness) || calls != 1 {
					t.Fatal(pass, bpm, loud, uncertain, calls, err)
				}
			}
			var bpm, loud, cached bool
			err = db.QueryRow(`SELECT bpm IS NOT NULL, EXISTS(SELECT 1 FROM local_track_loudness),
				EXISTS(SELECT 1 FROM local_track_loudness_cache) FROM tracks WHERE id=7`).Scan(&bpm, &loud, &cached)
			if err != nil || bpm != fields.BPM || loud != fields.Loudness || cached != fields.Loudness {
				t.Fatal(bpm, loud, cached, err)
			}
		})
	}
}

func TestAnalysisScopeAndSelection(t *testing.T) {
	src, db, file := analysisFixture(t, true)
	ctx := t.Context()
	before, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Analyze(ctx, src, Scope{}, AnalysisOptions{}, nil, nil); err == nil {
		t.Fatal("no field selected")
	}
	if _, err := db.Exec("INSERT INTO tracks(id,path,file_size,modified_ms) SELECT 8,path,file_size,modified_ms FROM tracks WHERE id=7"); err != nil {
		t.Fatal(err)
	}
	selectRefs := func(yield func(Ref, error) bool) {
		for _, ref := range []Ref{
			{Source: "other", ID: "7", RawPath: file},
			{Source: src.Path, ID: "7", RawPath: "other.wav"},
			{Source: src.Path, ID: "8", RawPath: file}, // Outside the liked scope.
			{Source: src.Path, ID: "7", RawPath: file},
		} {
			if !yield(ref, nil) {
				return
			}
		}
	}
	p, err := Analyze(ctx, src, Scope{Kind: "liked"}, AnalysisOptions{BPM: true}, selectRefs, nil)
	if err != nil || p != (Progress{Seen: 4, BPM: 1, Skipped: 3, Unmatched: 3}) {
		t.Fatal(p, err)
	}
	var bpm float64
	var untouched bool
	err = db.QueryRow(`SELECT bpm, (SELECT bpm IS NULL FROM tracks WHERE id=8)
		AND NOT EXISTS(SELECT 1 FROM local_track_loudness) AND NOT EXISTS(SELECT 1 FROM local_track_loudness_cache)
		FROM tracks WHERE id=7`).Scan(&bpm, &untouched)
	if err != nil || !untouched || math.Abs(bpm-120) > .1 {
		t.Fatal(bpm, untouched, err)
	}
	after, err := os.Stat(file)
	if err != nil || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("analysis changed audio", err)
	}
}

func TestAnalysisGuards(t *testing.T) {
	for _, change := range []string{"pending", "move", "rewrite", "cancel", "conflict", "identity", "cache failure", "unreliable"} {
		t.Run(change, func(t *testing.T) {
			src, db, file := analysisFixture(t, false)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			a, err := newAnalyzer(src, Scope{}, AnalysisOptions{BPM: true, Loudness: true})
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			item, err := a.lookup(ctx, a.db, "7")
			if err != nil {
				t.Fatal(err)
			}
			a.measure = func(_ context.Context, path string, track target) (analysis.Result, error) {
				var e error
				r := analysis.Result{BPM: 128, Confidence: .9, Loudness: &analysis.Loudness{Integrated: -15, Peak: .7}}
				switch change {
				case "pending":
					_, e = db.Exec("INSERT INTO track_tag_writes VALUES(?)", []byte(file))
				case "move":
					_, e = db.Exec("UPDATE tracks SET path='moved'")
				case "rewrite":
					e = os.WriteFile(path, []byte("updated"), 0600)
				case "cancel":
					cancel()
				case "conflict":
					_, e = db.Exec("UPDATE tracks SET bpm=132")
				case "identity":
					_, e = db.Exec("PRAGMA application_id=0")
				case "cache failure":
					_, e = db.Exec("INSERT INTO local_track_loudness_cache(track_id) VALUES(7)")
				case "unreliable":
					r.Confidence = .3
				}
				if e != nil {
					t.Fatal(e)
				}
				return r, nil
			}
			bpm, loud, _, e := a.one(ctx, item)
			partial := change == "conflict" || change == "unreliable"
			if bpm || loud != partial || (e == nil) != partial || change == "cancel" && !errors.Is(e, context.Canceled) {
				t.Fatal(bpm, loud, e)
			}
			var saved float64
			var n int
			if err := db.QueryRow("SELECT coalesce(bpm,0),(SELECT count(*) FROM local_track_loudness) FROM tracks").Scan(&saved, &n); err != nil || (n == 1) != partial || change == "conflict" && saved != 132 || change != "conflict" && saved != 0 {
				t.Fatal(saved, n, err)
			}
		})
	}
}
