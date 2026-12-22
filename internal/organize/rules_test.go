package organize

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"

	"meikotag/internal/media"
)

func TestFilterCombinations(t *testing.T) {
	song := media.Summary{Title: "1. 風", Artist: "A / B", Format: "FLAC", HasCover: true, Rate: 96000, Millis: 96001}
	tags := media.Tags{"ARTIST": {"A", "B"}, "GENRE": {"ＰＯＰ", "Folk"}, "TRACKNUMBER": {"03/11"}}
	f := Filter{Rows: []Condition{{Field: "GENRE", Op: "has", Value: "pop"}, {Field: "ARTIST", Op: "is", Value: "b"}, {Field: "TRACKNUMBER", Op: "range", Value: "2", High: "3"}, {Field: "@COVER", Op: "set"}, {Field: "@TIME", Op: "gt", Value: "96"}, {Field: "TITLE", Op: "regex", Value: "^1[.]"}}}
	p, err := f.Compile()
	if err != nil || !p.NeedsTags() || !p.Match(song, tags) {
		t.Fatal(err)
	}
	tags["TITLE"] = nil
	if p.Match(song, tags) {
		t.Fatal("draft clearing did not override the index")
	}
	f.Any = true
	p, err = f.Compile()
	if err != nil || !p.Match(song, tags) {
		t.Fatal(err)
	}
	f = Filter{Rows: []Condition{{Field: "GENRE", Op: "not", Value: "folk"}}}
	if p, _ := f.Compile(); p.Match(song, tags) {
		t.Fatal("exclusion ignores a value")
	}
	for _, c := range []Condition{{Field: "TITLE", Op: "regex", Value: "["}, {Field: "TRACKNUMBER", Op: "range", Value: "4", High: "1"}, {Field: "TITLE", Op: "lt", Value: "NaN"}, {Field: "@UNKNOWN", Op: "empty"}, {Field: "LYRICS", Op: "set"}} {
		if _, e := (Filter{Rows: []Condition{c}}).Compile(); e == nil {
			t.Fatal(c)
		}
	}
}

func TestActionPipeline(t *testing.T) {
	input := media.Tags{"TITLE": {"01 - １２　Sky "}, "GENRE": {"Pop / Rock / pop"}, "COMMENT": {"原文"}, "ARTIST": {"A", "B"}}
	rules := Rules{Where: Filter{Rows: []Condition{{Field: "COMMENT", Op: "set"}}}, Steps: []Action{
		{Field: "TITLE", Op: "narrow"}, {Field: "TITLE", Op: "trim"}, {Field: "TITLE", Op: "regex", From: "^[0-9]+ - (.*)$", To: "$1"},
		{Field: "GENRE", Op: "split", From: " / "}, {Field: "GENRE", Op: "unique"}, {Field: "GENRE", Op: "append", From: "rock；Jazz"},
		{Field: "COMMENT", Op: "set", From: "天；空"}, {Field: "ALBUM", Op: "copyEmpty", From: "TITLE"},
		{Field: "ARTIST", Op: "fill", From: "C"}, {Field: "X-STAMP", Op: "set", From: "A"}, {Field: "X-STAMP", Op: "clear"}, {Field: "TITLE", Op: "clear", Disabled: true},
	}}
	p, err := rules.Compile()
	if err != nil {
		t.Fatal(err)
	}
	patch, _, err := p.Apply(media.Summary{}, input)
	if err != nil || patch.Tags.First("TITLE") != "12 Sky" || patch.Tags.First("ALBUM") != "12 Sky" || !slices.Equal(patch.Tags["GENRE"], []string{"Pop", "Rock", "Jazz"}) || !slices.Equal(patch.Tags["COMMENT"], []string{"天；空"}) || len(patch.Tags) != 4 {
		t.Fatal(err, patch.Tags)
	}
	if input.First("TITLE") != "01 - １２　Sky " || input.First("GENRE") != "Pop / Rock / pop" {
		t.Fatal("changed original tags")
	}
	if patch, _, err = p.Apply(media.Summary{}, media.Tags{}); err != nil || !patch.Empty() {
		t.Fatal("condition ignored", err)
	}
	clear, _ := (Rules{Steps: []Action{{Field: "ARTIST", Op: "clear"}, {Field: "LABEL", Op: "copy", From: "ARTIST"}}}).Compile()
	patch, _, err = clear.Apply(media.Summary{Artist: "A"}, input)
	if vs, ok := patch.Tags["ARTIST"]; !ok || len(vs) > 0 || len(patch.Tags) != 1 || err != nil {
		t.Fatal("clear not explicit", patch, err)
	}
}

func TestActionGuards(t *testing.T) {
	for _, act := range []Action{{Field: "TITLE", Op: "regex", From: "("}, {Field: "LYRICS:WORD", Op: "clear"}, {Field: "METADATA_BLOCK_PICTURE", Op: "set", From: "x"}, {Field: "TITLE", Op: "copy", From: "title"}, {Field: "@FILE", Op: "clear"}, {Field: "TITLE", Op: "encoding", From: "UTF-8", To: "UTF-8"}} {
		if _, err := (Rules{Steps: []Action{act}}).Compile(); err == nil {
			t.Fatal(act)
		}
	}
	for _, tc := range []struct {
		act    Action
		values []string
	}{
		{Action{Field: "TITLE", Op: "replace", From: "a", To: ""}, []string{"a"}},
		{Action{Field: "TITLE", Op: "regex", From: "a", To: "b"}, []string{strings.Repeat("a", 8193)}},
		{Action{Field: "TITLE", Op: "replace", From: "a", To: strings.Repeat("x", 4096)}, []string{strings.Repeat("a", 100), strings.Repeat("a", 100)}},
		{Action{Field: "MUSICBRAINZ_TRACKID", Op: "clear"}, []string{"one", "two"}},
	} {
		p, err := (Rules{Steps: []Action{{Field: "ALBUM", Op: "fill", From: "new"}, tc.act}}).Compile()
		if err != nil {
			t.Fatal(err)
		}
		patch, _, err := p.Apply(media.Summary{}, media.Tags{tc.act.Field: tc.values})
		if err == nil || !patch.Empty() {
			t.Fatal("partial proposal on guarded failure", tc.act.Op)
		}
	}
}
func TestRepairEncoding(t *testing.T) {
	for _, id := range []string{"GB18030", "Big5", "Shift JIS", "UTF-8", "EUC-JP", "EUC-KR"} {
		src, err := codec(id).NewEncoder().Bytes([]byte("音楽"))
		if err != nil {
			src, err = codec(id).NewEncoder().Bytes([]byte("音"))
		}
		if err != nil {
			t.Fatal(err)
		}
		wrong, err := codec("Latin-1").NewDecoder().Bytes(src)
		if err != nil {
			t.Fatal(err)
		}
		fixed, err := Recode(string(wrong), "Latin-1", id)
		if err != nil || fixed != "音楽" && fixed != "音" {
			t.Fatal(id, err, fixed)
		}
	}
	for _, s := range []string{"你好", "Â", "�"} {
		if _, e := Recode(s, "Latin-1", "UTF-8"); e == nil {
			t.Fatal("lossy result accepted", s)
		}
	}
	if runtime.GOOS == "windows" {
		simple, err := convertHan("音樂與風", false)
		if err != nil || simple != "音乐与风" {
			t.Fatal(simple, err)
		}
		trad, err := convertHan(simple, true)
		if err != nil || trad != "音樂與風" {
			t.Fatal(trad, err)
		}
	}
}
func TestCreditReview(t *testing.T) {
	p, err := (Rules{Steps: []Action{{Field: "ALBUMARTIST", Op: "copyEmpty", From: "ARTIST"}}}).Compile()
	if err != nil {
		t.Fatal(err)
	}
	album := func() []media.Record {
		var rows []media.Record
		for i := range 3 {
			rows = append(rows, media.Record{Tags: media.Tags{"ALBUM": {"Sea"}, "ARTIST": {"West"}, "TRACKNUMBER": {fmt.Sprintf("%d/3", i+1)}}})
		}
		return rows
	}
	if warn := p.CreditWarnings(album()); !slices.Equal(warn, []string{"", "", ""}) {
		t.Fatal(warn)
	}
	for _, change := range []media.Tags{{"ARTIST": {"A", "B"}}, {"ARTIST": {"West feat. A"}}, {"COMPILATION": {"1"}}, {"TRACKNUMBER": {"4/3"}}, {"TRACKNUMBER": {"1/3"}}, {"TRACKTOTAL": {"10"}}, {"DISCNUMBER": {"1/2"}}} {
		rows := album()
		for k, vs := range change {
			rows[1].Tags[k] = vs
		}
		if warn := p.CreditWarnings(rows); slices.Contains(warn, "") {
			t.Fatal("unsafe credit", change, warn)
		}
	}
	if slices.Contains(p.CreditWarnings(album()[:2]), "") {
		t.Fatal("partial release")
	}
}
