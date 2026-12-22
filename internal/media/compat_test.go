package media

import (
	"bytes"
	"errors"
	"os"
	"testing"
)

func TestEchoWaveAliases(t *testing.T) {
	base := waveFixture("RIFF")
	at := bytes.Index(base, []byte("LIST"))
	end := bytes.LastIndex(base, []byte("data"))
	info := []byte("INFO")
	kv := func(k, v string) []byte {
		b := le.AppendUint32([]byte(k), uint32(len(v)+1))
		b = append(b, []byte(v)...)
		b = append(b, 0)
		if len(b)%2 == 1 {
			b = append(b, 0)
		}
		return b
	}
	for _, v := range [][2]string{{"TITL", "OldTitle"}, {"IRPD", "OldRecord"}, {"GNRE", "Rock"}} {
		info = append(info, kv(v[0], v[1])...)
	}
	b := append([]byte(nil), base[:at]...)
	b = append(b, "LIST"...)
	b = le.AppendUint32(b, uint32(len(info)))
	b = append(b, info...)
	b = append(b, base[end:]...)
	le.PutUint32(b[4:], uint32(len(b)-8))
	path := fixture(t, "wav", b)
	before, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	after, _, err := Save(t.Context(), before, Patch{Tags: Tags{"TITLE": {"NewTitle"}, "ALBUM": {"NewRecord"}, "GENRE": {"Pop"}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if before.Title != "OldTitle" || before.Album != "OldRecord" || before.Tags.First("GENRE") != "Rock" {
		t.Fatal(before.Tags)
	}
	if after.Title != "NewTitle" || after.Album != "NewRecord" || after.Tags.First("GENRE") != "Pop" || bytes.Contains(raw, info) || !bytes.Contains(raw, kv("TITL", "NewTitle")) || !bytes.Contains(raw, kv("IRPD", "NewRecord")) || !bytes.Contains(raw, kv("GNRE", "Pop")) || !bytes.Contains(raw, sound) {
		t.Fatal("INFO aliases or sound corrupted")
	}
}
func TestSameStampProtection(t *testing.T) {
	path := fixture(t, "flac", flacFixture())
	r, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	save := func(r Record, name string) (Record, Receipt, error) {
		return Save(t.Context(), r, Patch{Tags: Tags{"TITLE": {name}}}, true)
	}
	r, _, err = save(r, "Alpha")
	if err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	newer, rec, err := save(r, "Gamma")
	if err != nil {
		t.Fatal(err)
	}
	if e := os.Chtimes(path, info.ModTime(), info.ModTime()); e != nil {
		t.Fatal(e)
	}
	if now, e := FileStamp(path); e != nil || now != r.Stamp {
		t.Fatal("fixture must preserve stamp", e)
	}
	if _, _, e := save(r, "Omega"); !errors.Is(e, ErrChanged) {
		t.Fatal(e)
	}
	if current, e := Read(path); e != nil || current.Title != newer.Title {
		t.Fatal(current.Title, e)
	}
	rec.After = r.Stamp
	if _, e := Restore(rec); e != nil {
		t.Fatal(e)
	}
}
func TestAuxiliaryLyricsAreNotOriginal(t *testing.T) {
	for _, ext := range []string{"flac", "wav", "dsf", "dff"} {
		f := map[string][]byte{"flac": flacFixture(), "wav": waveFixture("RIFF"), "dsf": dsfFixture(), "dff": dffFixture(false)}
		path := fixture(t, ext, f[ext])
		r, err := Read(path)
		if err != nil {
			t.Fatal(err)
		}
		r, _, err = Save(t.Context(), r, Patch{Tags: Tags{"LYRICS": nil, "LYRICS:TRANSLATION": {"translated"}, "LYRICS:SOURCE": {"old"}}}, false)
		if err != nil || r.HasLyrics {
			t.Fatal(ext, err, r.Tags)
		}
		s, err := Probe(path)
		if err != nil || s.HasLyrics {
			t.Fatal(ext, err, s)
		}
	}
}
func TestGuardDetectsInPlaceEditDuringSave(t *testing.T) {
	path := fixture(t, "flac", flacFixture())
	r, e := Read(path)
	if e != nil {
		t.Fatal(e)
	}
	r, _, e = Save(t.Context(), r, Patch{Tags: Tags{"TITLE": {"Alpha"}}}, true)
	if e != nil {
		t.Fatal(e)
	}
	swap := func() error {
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.Contains(b, []byte("Alpha")) {
			t.Fatal("fixture")
		}
		if err = os.WriteFile(path, bytes.Replace(b, []byte("Alpha"), []byte("Gamma"), 1), 0600); err != nil {
			return err
		}
		return os.Chtimes(path, info.ModTime(), info.ModTime())
	}
	if _, _, e = SaveGuarded(t.Context(), r, Patch{Tags: Tags{"TITLE": {"Omega"}}}, true, swap); !errors.Is(e, ErrChanged) {
		t.Fatal("guard missed edit", e)
	}
	if now, e := Read(path); e != nil || now.Title != "Gamma" {
		t.Fatal(now.Title, e)
	}
}
