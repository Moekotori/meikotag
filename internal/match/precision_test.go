package match

import (
	"strings"
	"testing"

	"meikotag/internal/media"
)

func TestUserThresholdBoundary(t *testing.T) {
	q := Query{Title: "Waves", Artist: "Seaside", Album: "Tide", Millis: 215000}
	x := newCandidate(LRCLib, "7", "Wavez", q.Artist, q.Album, q.Millis)
	x.Lyrics = "[00:03]Waves"
	list := []Candidate{x}
	Rank(q, list)
	if list[0].Score.Total != 80 || list[0].Score.Warning != "" {
		t.Fatal(list[0].Score)
	}
	c := NewClient()
	for _, minimum := range []int{79, 80, 81, 96, 100} {
		d, reason := c.ResolveBatch(t.Context(), list, OnlyLyrics, minimum, media.Record{}, true)
		if (reason == "") != (minimum <= 80) || (d.Candidate.ID == "7") != (minimum <= 80) {
			t.Fatal(minimum, d, reason)
		}
		opt := Options{Routes: Routes{Lyrics: LRCLib}}
		p, err := c.ProposeRouted(t.Context(), media.Record{}, Result{List: list}, OnlyLyrics, opt, minimum, true)
		if err != nil || p.Approved != (minimum <= 80) || (!p.Patch.Empty()) != p.Approved {
			t.Fatal(minimum, p, err)
		}
	}
	list[0].Score.Total = 79
	if _, reason := Automatic(list, 80, true); !strings.Contains(reason, "79%") || !strings.Contains(reason, "80%") {
		t.Fatal(reason)
	}
	list[0].Score.Total = 80
	other := list[0]
	other.Source = QQ
	if !fallbackRecording(list[0], other, 80) || fallbackRecording(list[0], other, 81) {
		t.Fatal("fallback ignored configured threshold")
	}
	for _, invalid := range []int{-10, 0, 101, 1 << 20} {
		if Threshold(invalid) != DefaultThreshold {
			t.Fatal(invalid)
		}
	}
}

func TestMatchReviewReason(t *testing.T) {
	score := Evidence{Total: 79, Warning: "录音时长不一致"}
	if _, got := Automatic([]Candidate{{Score: score}}, 96, false); got != score.Warning {
		t.Fatalf("score hid the recording conflict: %q", got)
	}
	for _, e := range []Evidence{score, {Total: 95}, {Total: 96}, {Total: 100, otherRelease: true}} {
		for _, minimum := range []int{0, 79, 96, 101} {
			for _, lyricsOnly := range []bool{true, false} {
				_, reason := Automatic([]Candidate{{Score: e}}, minimum, lyricsOnly)
				if e.Accepts(minimum, lyricsOnly) != (reason == "") || reason != e.ReviewReason(minimum, lyricsOnly) {
					t.Fatalf("inconsistent rule for %+v, threshold %d, lyrics only %v", e, minimum, lyricsOnly)
				}
			}
		}
	}
}

func TestRecordingGuardsAtLowThreshold(t *testing.T) {
	q := Query{Title: "Piano Concerto No. 18", Artist: "北山", Album: "Sea", Millis: 210000, ISRC: "JPABC1234567"}
	for _, change := range []func(*Query){
		func(c *Query) { c.Title = "Piano Concerto No. 19" },
		func(c *Query) { c.Title += " (Live)" },
		func(c *Query) { c.Album = "Live at Home" },
		func(c *Query) { c.Title += "_Instrumental" },
		func(c *Query) { c.Artist = "南山" },
		func(c *Query) { c.Millis += 5000 },
		func(c *Query) { c.ISRC = "JPABC1234568" },
		func(c *Query) { c.Title = "" },
	} {
		c := q
		change(&c)
		list := []Candidate{{Query: c}}
		Rank(q, list)
		if _, reason := Automatic(list, 1, true); reason == "" {
			t.Fatalf("unsafe match: %+v", list[0])
		}
	}
	q.ISRC = ""
	v := q
	v.Album = "Unrelated Collection"
	list := []Candidate{{Query: v}}
	Rank(q, list)
	if _, reason := Automatic(list, 80, false); reason == "" {
		t.Fatal("wrong album applied")
	}
	if _, reason := Automatic(list, 80, true); reason != "" {
		t.Fatal("trusted lyrics refused", reason)
	}
	v = q
	v.Millis = 0
	list[0].Query = v
	Rank(q, list)
	if _, reason := Automatic(list, 1, true); reason == "" {
		t.Fatal("missing recording evidence")
	}
}

func TestEditionIdentityAndInference(t *testing.T) {
	q := Query{Title: "Summer Breeze (A Remix)", Artist: "Sea", Album: "Hits Vol. 1", Millis: 198000}
	v := q
	v.Title = "Summer Breeze (B Remix)"
	if Compare(q, v).Conflict(true) == "" {
		t.Fatal("two named remixes were treated as identical")
	}
	v = q
	v.Album = "Hits Vol. 2"
	if Compare(q, v).Conflict(false) == "" {
		t.Fatal("wrong volume")
	}
	q.Title, v.Title, v.Album = "abcdefghij", "abcdefghxy", q.Album
	if Compare(q, v).Conflict(false) == "" {
		t.Fatal("multiple changed letters")
	}
	for _, path := range []string{"01 - Sea - Waves.flac", "Waves - Sea.flac"} {
		x := FromTrack(media.Record{Summary: media.Summary{Path: path, Title: "Waves", Millis: q.Millis}})
		if x.Artist != q.Artist || !x.FromName || x.ReviewBeforeSearch(80) != "" || x.ReviewBeforeSearch(96) == "" {
			t.Fatal(path, x)
		}
	}
	x := FromTrack(media.Record{Summary: media.Summary{Path: "Part - One.flac", Title: "Waves", Millis: q.Millis}})
	if x.Artist != "" || x.ReviewBeforeSearch(1) == "" {
		t.Fatal("unrelated file name", x)
	}
	q.Millis, q.ISRC = 0, "JP-ABC-12-34567"
	if q.ReviewBeforeSearch(89) != "" || q.ReviewBeforeSearch(90) == "" {
		t.Fatal("missing duration with ISRC")
	}
}

func TestOnlyMissingSources(t *testing.T) {
	opt := Options{Routes: Routes{Tags: ITunes, Cover: QQ, Lyrics: LRCLib}}
	r := media.Record{Summary: media.Summary{HasCover: true}, Tags: media.Tags{
		"LYRICS": {"l"}, "LYRICS:ROMANIZATION": {"r"}, "LYRICS:TRANSLATION": {"t"}, "LYRICS:WORD": {"w"},
	}}
	x := newCandidate(ITunes, "1", "Waves", "Sea", "Album", 192000)
	x.Score = Compare(x.Query, x.Query)
	scope, filtered := opt.ForFill(All, r, true)
	if scope != OnlyTags || filtered.Routes.permits(QQ, scope, filtered) || filtered.Routes.permits(LRCLib, scope, filtered) || !filtered.Routes.permits(ITunes, scope, filtered) {
		t.Fatal(scope, filtered)
	}
	c := NewClient()
	list := Result{List: []Candidate{x}}
	p, err := c.ProposeRouted(t.Context(), r, list, All, opt, 96, true)
	if err != nil || !p.Approved || p.Missing != "" || p.Patch.Tags.First("TITLE") != "Waves" || p.Patch.ChangeCover {
		t.Fatal(p, err)
	}
	delete(r.Tags, "LYRICS")
	scope, filtered = opt.ForFill(All, r, true)
	if scope != All || filtered.Routes.permits(QQ, scope, filtered) || !filtered.Routes.permits(LRCLib, scope, filtered) {
		t.Fatal(scope, filtered)
	}
	p, err = c.ProposeRouted(t.Context(), r, list, All, opt, 96, true)
	if err != nil || p.Approved || !strings.Contains(p.Note, LRCLib) {
		t.Fatal("required lyrics route bypassed", p, err)
	}
	if scope, untouched := opt.ForFill(All, r, false); scope != All || untouched != opt {
		t.Fatal(scope, untouched)
	}
}

func TestCreditEquivalenceAndAmbiguity(t *testing.T) {
	q := Query{Title: "Cloud (feat. Rain)", Artist: "Sky", Album: "Weather", Millis: 172000}
	v := Query{Title: "Cloud", Artist: "Sky / Rain", Album: q.Album, Millis: q.Millis}
	z := v
	z.Artist = "Sky feat. Rain"
	list := []Candidate{{Query: q}, {Query: v}, {Query: z}}
	Rank(q, list)
	for _, x := range list {
		if x.Score.Total != 100 || x.Score.Warning != "" {
			t.Fatal("equivalent credits", x)
		}
	}
	if _, reason := Automatic(list, 96, false); reason != "" {
		t.Fatal(reason)
	}
	if len(Group(list)) != 1 {
		t.Fatal("identical recording shown repeatedly")
	}
	v.Artist = "Sky / Wind"
	if Compare(q, v).Warning == "" {
		t.Fatal("different guests were merged")
	}
	v = q
	v.Title = "Cloud (feat. Rayn)"
	if Compare(q, v).Conflict(true) == "" {
		t.Fatal("similarly named guest was accepted")
	}
	if similarity(strings.Repeat("海", 121), strings.Repeat("海", 120)+"风") == 100 {
		t.Fatal("rounded away a changed character")
	}
	q = Query{Title: "Song", Artist: "Artist", Millis: 205000, FromName: true}
	v = q
	v.FromName = false
	list = []Candidate{{Query: v}}
	Rank(q, list)
	if _, reason := Automatic(list, 80, false); reason != "" {
		t.Fatal(reason)
	}
	if _, reason := Automatic(list, 90, false); reason == "" {
		t.Fatal("inferred title exceeded score limit")
	}
	list[0].Album = "A"
	b := list[0]
	b.Album = "B"
	if _, reason := Automatic(append(list, b), 80, false); reason == "" {
		t.Fatal("ambiguous editions")
	}
	b = list[0]
	c := b
	b.ISRC, c.ISRC = "JPABC1234567", "JPABC1234568"
	if _, reason := Automatic(append(list, b, c), 80, true); reason == "" {
		t.Fatal("an unlabelled hit hid conflicting ISRCs")
	}
}
