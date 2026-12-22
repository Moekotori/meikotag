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

func analysisFixture(t testing.TB, gpui, decode bool) (Source, *sql.DB, string) {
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
	schema := `CREATE TABLE tracks(id INTEGER PRIMARY KEY,path TEXT,title TEXT,artist TEXT,album TEXT,duration REAL,bpm REAL,library_hidden INTEGER DEFAULT 0,
 file_size INTEGER,modified_ms INTEGER,cue_hidden INTEGER DEFAULT 0,cue_file TEXT,cue_start REAL,cue_end REAL,tagged_integrated_lufs REAL);
 CREATE TABLE remote_tracks(track_id INTEGER PRIMARY KEY);
 CREATE TABLE track_tag_writes(path BLOB);
 CREATE TABLE liked_tracks(track_id INTEGER PRIMARY KEY);
 INSERT INTO liked_tracks VALUES(7);
 CREATE TABLE local_track_loudness(track_id INTEGER PRIMARY KEY,integrated_lufs REAL NOT NULL,peak REAL) STRICT;
 CREATE TABLE local_track_loudness_cache(track_id INTEGER PRIMARY KEY,file_bytes INTEGER,modified_seconds INTEGER,modified_nanos INTEGER,histogram TEXT) STRICT;`
	insert := "INSERT INTO tracks(id,path,file_size,modified_ms) VALUES(7,?,?,?)"
	if !gpui {
		schema = `CREATE TABLE tracks(id TEXT PRIMARY KEY,path TEXT,title TEXT,artist TEXT,album TEXT,duration REAL,bpm REAL,library_hidden INTEGER DEFAULT 0,
   size_bytes INTEGER,mtime_ms INTEGER,missing INTEGER DEFAULT 0,bpm_confidence REAL,beat_offset_ms REAL,analysis_status TEXT DEFAULT 'none',analysis_version INTEGER,analysis_error TEXT,analysis_updated_at TEXT,
   field_sources_json TEXT DEFAULT '{"title":"manual"}',updated_at TEXT,replay_gain_track_gain_db REAL,replay_gain_track_peak REAL,replay_gain_integrated_lufs REAL,replay_gain_source TEXT,replay_gain_status TEXT DEFAULT 'none',
   replay_gain_version INTEGER,replay_gain_error TEXT,replay_gain_updated_at TEXT);
   CREATE TABLE replay_gain_measurements(track_id TEXT PRIMARY KEY,integrated_lufs REAL,peak REAL,histogram_json TEXT,version INTEGER,updated_at TEXT);`
		insert = "INSERT INTO tracks(id,path,size_bytes,mtime_ms) VALUES('7',?,?,?)"
	}
	if _, err = db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(insert, file, info.Size(), info.ModTime().Round(time.Millisecond).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	return src, db, file
}

func TestAnalysisRoundTrip(t *testing.T) {
	for _, gpui := range []bool{true, false} {
		src, db, file := analysisFixture(t, gpui, true)
		ctx := t.Context()
		scope := Scope{}
		if gpui {
			scope.Kind = "liked"
		}
		p, e := Analyze(ctx, src, scope, nil, nil)
		if e != nil || p.BPM != 1 || p.Loudness != 1 {
			t.Fatalf("%+v %v", p, e)
		}
		var bpm, lufs, peak float64
		var valid bool
		q := `SELECT bpm,integrated_lufs,peak,json_array_length(histogram,'$.loudness')>0 AND file_bytes=file_size FROM tracks JOIN local_track_loudness ON track_id=id JOIN local_track_loudness_cache USING(track_id)`
		if !gpui {
			q = `SELECT bpm,integrated_lufs,peak,version=3 AND json_array_length(histogram_json)=1001 AND analysis_version=5 AND json_extract(field_sources_json,'$.title')='manual' AND replay_gain_track_gain_db=-18-integrated_lufs FROM tracks JOIN replay_gain_measurements ON track_id=id`
		}
		if err := db.QueryRow(q).Scan(&bpm, &lufs, &peak, &valid); err != nil || !valid || math.Abs(bpm-120) > .1 || lufs >= -5 || lufs < -35 || peak <= .1 || peak > 1 {
			t.Fatal(err, bpm, lufs, peak, valid)
		}
		if gpui {
			decoder, _ := analysis.Decoder()
			standalone, err := analysis.Measure(ctx, decoder, file, false, true)
			if err != nil || standalone.Loudness == nil || standalone.Loudness.Integrated != lufs || standalone.Loudness.Peak != peak {
				t.Fatal("combined analysis changed loudness", err, lufs, peak)
			}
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
		p, e = Analyze(ctx, src, scope, nil, nil)
		if e != nil || p.Skipped != 1 {
			t.Fatal(p, e)
		}
	}
}

func TestAnalysisGuards(t *testing.T) {
	for _, change := range []string{"pending", "move", "rewrite", "cancel", "conflict", "cache failure", "unreliable"} {
		t.Run(change, func(t *testing.T) {
			src, db, file := analysisFixture(t, true, false)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			a, err := newAnalyzer(src, Scope{})
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			item, err := a.lookup(ctx, a.db, "7")
			if err != nil {
				t.Fatal(err)
			}
			a.measure = func(_ context.Context, path string, bpm, loud bool) (analysis.Result, error) {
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
				case "cache failure":
					_, e = db.Exec("CREATE TRIGGER reject BEFORE INSERT ON local_track_loudness_cache BEGIN SELECT RAISE(ABORT,'fail'); END")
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
