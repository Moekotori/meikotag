package uiapp

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/media"
)

func TestEditionReview(t *testing.T) {
	for _, k := range []string{"LYRICIST", "LABEL", "ISRC", "LANGUAGE", "ARTISTS", "ALBUMARTISTS"} {
		v := []string{"A；B", "test\\name", "1;2"}
		if !slices.Equal(fieldValues(k, fieldText(k, v)), v) {
			t.Fatal(k)
		}
	}
	columns := []string{"TITLE", "RELEASECOUNTRY", "LYRICIST"}
	before := media.Tags{"TITLE": {"Part 1", "Part 2"}, "RELEASECOUNTRY": {"JP", "US"}, "LYRICIST": {"A；B", "C"}}
	cells := make([]string, len(columns))
	for i, k := range columns {
		cells[i] = fieldText(k, before[k])
	}
	if patch, err := pastedRow(before, columns, cells, false, false); err != nil || !patch.Empty() {
		t.Fatal(patch, err)
	}
	cells[0] = "Other"
	if _, err := pastedRow(before, columns, cells, false, false); err == nil {
		t.Fatal("collapsed scalar values")
	}
	if patch, err := pastedRow(before, columns, cells, true, false); err != nil || !patch.Empty() {
		t.Fatal(patch, err)
	}
	var g gainState
	for _, n := range []string{"0/2", "1/2"} {
		if err := g.include(media.Tags{"TRACKNUMBER": {n}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.complete(); err != nil {
		t.Fatal(err)
	}
	if g.include(media.Tags{"TRACKNUMBER": {"0"}}) == nil {
		t.Fatal("duplicate 0")
	}
	row := planFile{}
	r := media.Record{Summary: media.Summary{Format: "OPUS"}, Tags: media.Tags{"REPLAYGAIN_TRACK_GAIN": {"1 dB"}}}
	next := media.Tags{"R128_TRACK_GAIN": {"10"}}
	var req gainRequest
	req.reviewOpus(&row, r, next)
	if row.caution == "" || len(next) != 1 {
		t.Fatal(row, next)
	}
	req.migrate = true
	row = planFile{}
	req.reviewOpus(&row, r, next)
	if row.caution != "" || len(next) != 2 || next["REPLAYGAIN_TRACK_GAIN"] != nil {
		t.Fatal(row, next)
	}
	row.proposal = media.Patch{Tags: next}
	row.omitted = map[string]bool{"R128_TRACK_GAIN": true}
	if !row.patch().Empty() || row.ready() {
		t.Fatal("omitted R128 still cleared ReplayGain")
	}
}
func TestPhysicalView(t *testing.T) {
	frame := make([]byte, 417)
	copy(frame, []byte{0xff, 0xfb, 0x90, 0})
	path := filepath.Join(t.TempDir(), "physical.mp3")
	if err := os.WriteFile(path, bytes.Repeat(frame, 24), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := media.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = media.Save(t.Context(), r, media.Patch{Tags: media.Tags{"TITLE": {"Example"}, "ARTIST": {"A feat. B"}, "ARTISTS": {"A", "B"}, "ALBUM": {"Preview"}, "DATE": {"2011"}, "ORIGINALDATE": {"1990"}}}, true); err != nil {
		t.Fatal(err)
	}
	a, tt := newTestView(t, path)
	tt.Resize(990, 640)
	eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.scanning.Peek() && !a.querying.Peek() })
	a.c.Post(func() { a.apply(a.current.Peek(), media.Patch{Tags: media.Tags{"ARTIST": {"Artist D"}}}) })
	tt.Advance(time.Second)
	tt.Key(ui.Cmd|ui.Alt, ui.KeyI)
	eventually(t, tt, func() bool { _, ok := tt.Find("仅看变更或提醒"); return ok })
	captureTagReview(t, tt, "physical")
	if err := tt.Click("仅看变更或提醒"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if a.physical.Peek() != nil || len(tt.Untracked()) > 0 {
		t.Fatal(tt.Untracked(), tt.Texts())
	}
}
