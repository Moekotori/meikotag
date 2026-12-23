package uiapp

import (
	"context"
	"meikotag/internal/analysis"
	"meikotag/internal/media"
	"testing"
)

func TestCanceledGainPreview(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req := &gainRequest{track: true, measure: func(context.Context, string) (*analysis.Loudness, error) { cancel(); return nil, ctx.Err() }}
	b := localPlan{reviewPlan: &reviewPlan{opt: planOptions{mode: gainMode, gain: req}, rows: make([]planFile, 1)}}
	if err := b.propose(ctx, 0, media.Record{}, media.Record{}); err != context.Canceled {
		t.Fatal(err)
	}
}

func TestReplayGainSelection(t *testing.T) {
	ctx := t.Context()
	if v := gainValues("OPUS", "TRACK", -21, .5); len(v) != 1 || v.First("R128_TRACK_GAIN") != "-512" {
		t.Fatal(v)
	}
	for _, tt := range []struct {
		name      string
		total     string
		different bool
	}{{"missing", "3", false}, {"valid", "2", false}, {"conflict", "2", true}} {
		t.Run(tt.name, func(t *testing.T) {
			idx := 0
			req := &gainRequest{track: true, album: true, measure: func(context.Context, string) (*analysis.Loudness, error) {
				l := &analysis.Loudness{Integrated: float64(-20 + 10*idx), Peak: float64(idx+1) / 2}
				l.Momentary[500+idx*100] = 10
				idx++
				return l, nil
			}}
			b := localPlan{reviewPlan: &reviewPlan{opt: planOptions{mode: gainMode, gain: req}, rows: make([]planFile, 2)}, budget: 1 << 20}
			for i := range 2 {
				r, err := media.Read(tempWave(t))
				if err != nil {
					t.Fatal(err)
				}
				r.Tags = media.Tags{"ALBUM": {"A"}, "TRACKNUMBER": {[]string{"1", "2"}[i]}, "TRACKTOTAL": {tt.total}}
				if tt.different && i == 1 {
					r.Tags["ALBUM"] = []string{"B"}
				}
				b.rows[i].original = r
				err = b.propose(ctx, i, r, r)
				if tt.different && i == 1 {
					if err == nil {
						t.Fatal("mixed albums")
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			err := b.finishGain()
			if tt.name == "missing" {
				if err == nil {
					t.Fatal("missing tracks")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			first, second := b.rows[0].proposal.Tags, b.rows[1].proposal.Tags
			if first.First("REPLAYGAIN_TRACK_GAIN") != "+2.00 dB" || second.First("REPLAYGAIN_TRACK_GAIN") != "-8.00 dB" || first.First("REPLAYGAIN_ALBUM_GAIN") != "-5.40 dB" || second.First("REPLAYGAIN_ALBUM_GAIN") != "-5.40 dB" || first.First("REPLAYGAIN_ALBUM_PEAK") != "1.00000000" {
				t.Fatal(first, second)
			}
		})
	}
}
