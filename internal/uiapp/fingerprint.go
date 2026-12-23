package uiapp

import (
	"context"
	"errors"
	"fmt"
	"meikotag/internal/analysis"
	"meikotag/internal/match"
	"meikotag/internal/media"
	"path/filepath"
	"strings"
)

const fingerprintMode = "声学指纹识别"

type acousticClient interface {
	FingerprintLookup(context.Context, string, string, int) ([]match.RecordingHit, error)
	RecordingReleases(context.Context, string, int) ([]match.Album, int, error)
}
type recordingChoice struct {
	label, detail string
	recording     *match.RecordingHit
	album         *match.Album
	track         *match.Candidate
}
type fingerprintState struct {
	id             int64
	stamp          media.Stamp
	revision, path string
	seconds        int
	choices        []recordingChoice
	hit            *match.RecordingHit
	next           int
	prior          *fingerprintState
}

func (a *App) findRecording(ctx context.Context, c acousticClient, id int64, key string) (*fingerprintState, error) {
	page, err := a.db.Page(ctx, []int64{id})
	if err != nil {
		return nil, err
	}
	t, ok := page[id]
	if !ok {
		return nil, media.ErrChanged
	}
	if err := a.db.CheckCompletion(ctx, t, &media.RhythmFolders{}); err != nil {
		return nil, err
	}
	r, err := media.Read(t.Path)
	if err != nil {
		return nil, err
	}
	if t.Modified >= 0 && t.Stamp != r.Stamp {
		return nil, media.ErrChanged
	}
	fp, seconds, err := analysis.Fingerprint(ctx, r.Path, r.Millis)
	if err != nil {
		return nil, err
	}
	if now, e := media.FileStamp(r.Path); e != nil || now != r.Stamp {
		return nil, media.ErrChanged
	}
	hits, err := c.FingerprintLookup(ctx, key, fp, seconds)
	if err != nil {
		return nil, err
	}
	v := &fingerprintState{id: id, stamp: r.Stamp, revision: r.Revision, path: r.Path, seconds: seconds}
	for i, h := range hits {
		detail := fmt.Sprintf("相似度 %.1f%%   ·   %s", h.Similarity*100, h.ID)
		if h.Millis > 0 {
			detail = fmt.Sprintf("录音 %d 秒   ·   ", h.Millis/1000) + detail
		}
		v.choices = append(v.choices, recordingChoice{recording: &hits[i], label: first(h.Title, "未命名录音") + "   ·   " + h.Artist, detail: detail})
	}
	return v, nil
}
func (v *fingerprintState) releases(ctx context.Context, c acousticClient, h *match.RecordingHit, offset int) (*fingerprintState, error) {
	list, next, err := c.RecordingReleases(ctx, h.ID, offset)
	if err != nil {
		return nil, err
	}
	w := *v
	w.prior = v
	w.hit = h
	w.next = next
	w.choices = nil
	for i, x := range list {
		d := strings.TrimSpace(x.Country + "  " + x.Date + "  " + x.Medium + "  " + x.Label + "  " + x.Catalog + "  " + x.Barcode + "  " + x.Note)
		w.choices = append(w.choices, recordingChoice{album: &list[i], label: fmt.Sprintf("%s   ·   %s   ·   %d 首", x.Title, x.Artist, x.Count), detail: d + "   ·   " + x.ID})
	}
	if len(w.choices) == 0 {
		return nil, errors.New("此录音暂无可选发行版，可仅保留录音信息")
	}
	return &w, nil
}

func (v *fingerprintState) tracks(ctx context.Context, c onlineClient, album match.Album) (*fingerprintState, error) {
	items, err := c.AlbumTracks(ctx, album)
	if err != nil {
		return nil, err
	}
	w := *v
	w.prior = v
	w.next = 0
	w.choices = nil
	for _, x := range items {
		if !strings.EqualFold(x.Tags.First("MUSICBRAINZ_TRACKID"), v.hit.ID) || !strings.EqualFold(x.Tags.First("MUSICBRAINZ_ALBUMID"), album.ID) {
			continue
		}
		x.Tags = x.Tags.Copy()
		if ac := v.hit.Tags.First("ACOUSTID_ID"); ac != "" {
			x.Tags["ACOUSTID_ID"] = []string{ac}
		}
		label := fmt.Sprintf("碟 %s  ·  轨 %s   %s   ·   %s", x.Tags.First("DISCNUMBER"), x.Tags.First("TRACKNUMBER"), x.Title, x.Artist)
		w.choices = append(w.choices, recordingChoice{track: &x, label: label, detail: album.Title + "   ·   " + x.Tags.First("MUSICBRAINZ_RELEASETRACKID")})
	}
	if len(w.choices) == 0 {
		return nil, errors.New("该发行中没有对应录音，未套用其他轨目")
	}
	return &w, nil
}

func (v *fingerprintState) propose(candidate match.Candidate, empty bool, local media.Record) (media.Patch, string, error) {
	if local.ID != v.id || local.Stamp != v.stamp || local.Revision != v.revision || local.Path != v.path {
		return media.Patch{}, "", media.ErrChanged
	}
	if why := match.EditionOf(local.Tags).Conflict(match.EditionOf(candidate.Tags), false); why != "" {
		return media.Patch{}, "", errors.New(why)
	}
	p := (match.Resolved{Candidate: candidate}).ForTrack(match.OnlyTags, local, empty)
	msg := fmt.Sprintf("%s · 本地 %d 秒 · %s", filepath.Base(v.path), v.seconds, candidate.Tags.First("MUSICBRAINZ_TRACKID"))
	return p, msg, p.Validate()
}
