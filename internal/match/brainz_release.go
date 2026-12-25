package match

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"meikotag/internal/media"
)

type mbRelease struct {
	ID, Title, Country, Date, Barcode, Disambiguation string
	Count                                             int                 `json:"track-count"`
	Credit                                            []credit            `json:"artist-credit"`
	Group                                             struct{ ID string } `json:"release-group"`
	Labels                                            []struct {
		Catalog string `json:"catalog-number"`
		Label   struct{ Name string }
	} `json:"label-info"`
	Media []struct {
		Position      int
		Discs         []struct{ ID string }
		Format, Title string
		Count         int `json:"track-count"`
		Tracks        []struct {
			ID, Title string
			Length    int64
			Position  int
			Credit    []credit `json:"artist-credit"`
			Recording struct {
				ID, Title string
				Length    int64
				Credit    []credit `json:"artist-credit"`
				ISRCs     []string
				Relations []mbRelation
			}
		}
	}
}

type mbRelation struct {
	Type, Direction string
	Order           int `json:"ordering-key"`
	Attributes      []string
	Artist          struct{ Name, ID string }
	Work            *struct {
		Title, ID string
		Relations []mbRelation
	}
}

func distinct(parts []string, v string) []string {
	if v = strings.TrimSpace(v); v != "" && !slices.Contains(parts, v) {
		parts = append(parts, v)
	}
	return parts
}

func (r mbRelease) album() Album {
	a := Album{Source: MusicBrainz, ID: r.ID, Title: r.Title, Artist: credited(r.Credit), Country: r.Country, Date: r.Date, Count: r.Count, ArtURL: "https://coverartarchive.org/release/" + r.ID + "/front-1200", Barcode: r.Barcode, Note: r.Disambiguation}
	var labels, cats, formats []string
	for _, l := range r.Labels {
		labels = distinct(labels, l.Label.Name)
		cats = distinct(cats, l.Catalog)
	}
	for _, m := range r.Media {
		formats = distinct(formats, m.Format)
		if r.Count == 0 {
			a.Count += max(m.Count, len(m.Tracks))
		}
	}
	a.Label, a.Catalog, a.Medium = strings.Join(labels, " / "), strings.Join(cats, " / "), strings.Join(formats, " + ")
	return a
}

func (c *Client) readRelease(ctx context.Context, id string) (mbRelease, error) {
	var r mbRelease
	if !releaseID.MatchString(id) {
		return r, errors.New("无效的发行编号")
	}
	load := func(inc string) error {
		path := queryURL("https://musicbrainz.org/ws/2/release/"+id, map[string]string{"inc": inc, "fmt": "json"})
		return c.json(ctx, path, &r)
	}
	const basic = "recordings artist-credits labels release-groups isrcs discids"
	if err := load(basic + " recording-level-rels work-level-rels artist-rels work-rels"); err != nil {
		// Respect service throttling and cancellation. A gateway timeout on a
		// recursive work tree can still leave the recording list accessible.
		if ctx.Err() != nil || err != responseStatus(502) && err != responseStatus(504) {
			return r, err
		}
		if e := load(basic); e != nil {
			return r, e
		}
		r.Disambiguation = strings.TrimSpace(r.Disambiguation + "  ·  作品关系查询超时，仅有基础曲目")
	}
	if differentID(r.ID, id) {
		return r, errors.New("返回的发行编号不同，请重新核对版本")
	}
	r.ID = id
	return r, nil
}
func addArtists(t media.Tags, key string, authors []credit) {
	names := "ARTISTS"
	if key == "MUSICBRAINZ_ALBUMARTISTID" {
		names = "ALBUMARTISTS"
	}
	for _, a := range authors {
		if name := cmp.Or(a.Name, a.Artist.Name); name != "" && len(authors) > 1 {
			t[names] = append(t[names], name)
		}
		if a.Artist.ID != "" {
			t[key] = distinct(t[key], a.Artist.ID)
		}
	}
}
func addRelations(t media.Tags, rel []mbRelation) {
	for _, v := range rel {
		k := ""
		switch v.Type {
		case "composer", "lyricist", "conductor", "producer", "arranger", "engineer", "performer":
			k = strings.ToUpper(v.Type)
		case "mix":
			k = "MIXER"
		case "instrument", "vocal", "performing orchestra":
			role := strings.Join(v.Attributes, " / ")
			if role == "" {
				role = v.Type
			}
			k = "PERFORMER:" + strings.ToUpper(role)
		}
		if k != "" && v.Artist.Name != "" {
			t[k] = distinct(t[k], v.Artist.Name)
		}
	}
}
func addWorks(t media.Tags, rel []mbRelation) []media.Tags {
	var works []media.Tags
	addRelations(t, rel)
	for _, v := range rel {
		if v.Type != "performance" || v.Work == nil {
			continue
		}
		w := v.Work
		addRelations(t, w.Relations)
		part := media.Tags{}
		title := w.Title
		for _, p := range w.Relations {
			if p.Type != "parts" || p.Direction != "backward" || p.Work == nil || p.Work.Title == "" {
				continue
			}
			title = p.Work.Title
			set(part, "MOVEMENT", w.Title)
			if p.Order > 0 {
				numeric(part, "MOVEMENTNUMBER", p.Order)
			}
			set(part, "MUSICBRAINZ_MOVEMENTID", w.ID)
			set(part, "MUSICBRAINZ_PARENTWORKID", p.Work.ID)
			break
		}
		set(part, "WORK", title)
		set(part, "MUSICBRAINZ_WORKID", w.ID)
		if len(part) > 0 {
			works = append(works, part)
		}
		if title != "" {
			t["WORK"] = distinct(t["WORK"], title)
		}
		if w.ID != "" {
			t["MUSICBRAINZ_WORKID"] = distinct(t["MUSICBRAINZ_WORKID"], w.ID)
		}
	}
	if len(works) == 1 {
		maps.Copy(t, works[0])
		return nil
	}
	return works
}
func (c *Client) releaseTracks(ctx context.Context, a Album) ([]Candidate, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var r mbRelease
	if a.brainz != nil && strings.EqualFold(a.brainz.ID, a.ID) {
		r = *a.brainz
	} else {
		var err error
		r, err = c.readRelease(ctx, a.ID)
		if err != nil {
			return nil, err
		}
	}
	meta := r.album()
	var out []Candidate
	for _, m := range r.Media {
		if a.discID != "" {
			matched := false
			for _, disc := range m.Discs {
				if disc.ID == a.discID {
					matched = true
					break
				}
			}
			if !matched && (len(r.Media) != 1 || len(m.Discs) > 0) {
				continue
			}
			if len(out) > 0 {
				return nil, errors.New("多张碟片的 Disc ID 相同，请在整专匹配中选择")
			}
		}
		if m.Count > 0 && m.Count != len(m.Tracks) {
			return nil, fmt.Errorf("发行曲目表不完整，第 %d 碟取得 %d 首，声明 %d 首", m.Position, len(m.Tracks), m.Count)
		}
		for _, v := range m.Tracks {
			rec := v.Recording
			title := cmp.Or(v.Title, rec.Title)
			if title == "" {
				continue
			}
			authors := v.Credit
			if len(authors) == 0 {
				authors = rec.Credit
			}
			x := newCandidate(MusicBrainz, cmp.Or(v.ID, rec.ID), title, credited(authors), cmp.Or(meta.Title, a.Title), cmp.Or(v.Length, rec.Length))
			t := x.Tags
			set(t, "ALBUMARTIST", cmp.Or(meta.Artist, a.Artist))
			set(t, "DATE", cmp.Or(meta.Date, a.Date))
			set(t, "RELEASECOUNTRY", cmp.Or(meta.Country, a.Country))
			set(t, "MUSICBRAINZ_ALBUMID", a.ID)
			set(t, "MUSICBRAINZ_DISCID", a.discID)
			set(t, "MUSICBRAINZ_TRACKID", rec.ID)
			set(t, "MUSICBRAINZ_RELEASETRACKID", v.ID)
			set(t, "MUSICBRAINZ_RELEASEGROUPID", r.Group.ID)
			set(t, "LABEL", cmp.Or(meta.Label, a.Label))
			set(t, "CATALOGNUMBER", cmp.Or(meta.Catalog, a.Catalog))
			set(t, "BARCODE", cmp.Or(meta.Barcode, a.Barcode))
			set(t, "MEDIA", m.Format)
			set(t, "DISCSUBTITLE", m.Title)
			numeric(t, "TRACKNUMBER", v.Position)
			numeric(t, "TRACKTOTAL", len(m.Tracks))
			numeric(t, "DISCNUMBER", m.Position)
			numeric(t, "DISCTOTAL", len(r.Media))
			addArtists(t, "MUSICBRAINZ_ALBUMARTISTID", r.Credit)
			addArtists(t, "MUSICBRAINZ_ARTISTID", authors)
			x.ISRC = uniqueISRC(rec.ISRCs, "")
			set(t, "ISRC", x.ISRC)
			x.Works = addWorks(t, rec.Relations)
			x.IDs = EditionOf(t)
			out = append(out, x)
			if len(out) > 2000 {
				return nil, errors.New("发行版本超过 2,000 首")
			}
		}
	}
	if a.discID != "" && len(out) != a.Count {
		return nil, fmt.Errorf("未核对到完整碟片，取得 %d 首，日志 %d 首", len(out), a.Count)
	}
	if a.discID == "" && r.Count > 0 && len(out) != r.Count {
		return nil, fmt.Errorf("发行曲目表不完整，取得 %d 首，声明 %d 首", len(out), r.Count)
	}
	return out, nil
}
