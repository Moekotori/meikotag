package match

import (
	"cmp"
	"context"
	"errors"
	"meikotag/internal/media"
	"strconv"
	"strings"
)

func discogsTime(v string) int64 {
	parts := strings.Split(v, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0
	}
	var total int64
	for i, s := range parts {
		n, e := strconv.ParseInt(s, 10, 32)
		if e != nil || n < 0 || n > 999 || i > 0 && n > 59 {
			return 0
		}
		total = total*60 + n
	}
	return total * 1000
}
func discogsRoles(tags media.Tags, credits []discogsArtist) {
	for _, a := range credits {
		if a.Name == "" {
			continue
		}
		for _, v := range strings.Split(a.Role, ",") {
			role, _, _ := strings.Cut(strings.TrimSpace(v), " [")
			k := ""
			switch strings.ToLower(role) {
			case "composed by", "music by", "composer":
				k = "COMPOSER"
			case "lyrics by", "words by":
				k = "LYRICIST"
			case "arranged by":
				k = "ARRANGER"
			case "conductor", "producer", "engineer":
				k = strings.ToUpper(role)
			case "mixed by":
				k = "MIXER"
			case "remix":
				k = "REMIXER"
			case "piano", "guitar", "violin", "vocals", "drums", "bass", "orchestra", "cello", "flute":
				k = "PERFORMER:" + strings.ToUpper(role)
			}
			if k != "" {
				tags[k] = distinct(tags[k], cmp.Or(a.Anv, a.Name))
			}
		}
	}
}
func (c *Client) discogsTracks(ctx context.Context, a Album) ([]Candidate, error) {
	r, e := c.discogsForAlbum(ctx, a)
	if e != nil {
		return nil, e
	}
	a = r.album()
	var out []Candidate
	totals := map[int]int{}
	var discs []int
	maxDisc := 0
	for row := range r.rows() {
		if len(out) >= 2000 || len(row.parts) > 2000 {
			return nil, errors.New("此发行版本超过 2,000 首或单轨超过 2,000 段")
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		parent := row.parent
		title, ms := row.titleTime()
		artist := ""
		if len(row.parts) == 1 {
			artist = discogsByline(row.parts[0].Artists)
		}
		if parent != nil && artist == "" {
			artist = discogsByline(parent.Artists)
		}
		x := newCandidate(Discogs, a.ID+"/"+strconv.Itoa(len(out)+1), title, cmp.Or(artist, a.Artist), a.Title, ms)
		t := x.Tags
		set(t, "DISCOGS_RELEASE_ID", a.ID)
		set(t, "DISCOGS_POSITION", row.position)
		set(t, "ALBUMARTIST", a.Artist)
		set(t, "LABEL", a.Label)
		set(t, "BARCODE", a.Barcode)
		set(t, "CATALOGNUMBER", a.Catalog)
		set(t, "MEDIA", a.Medium)
		set(t, "DATE", a.Date)
		set(t, "RELEASECOUNTRY", a.Country)
		if len(r.Genres) > 0 {
			t["GENRE"] = r.Genres
		}
		if len(r.Styles) > 0 {
			t["STYLE"] = r.Styles
		}
		if parent != nil {
			set(t, "WORK", parent.Title)
			if len(row.parts) == 1 {
				set(t, "MOVEMENT", title)
				numeric(t, "MOVEMENTNUMBER", row.movement)
				numeric(t, "MOVEMENTTOTAL", row.total)
			}
			discogsRoles(t, parent.Extraartists)
		}
		for _, part := range row.parts {
			discogsRoles(t, part.Extraartists)
			if len(row.parts) > 1 {
				desc := strings.TrimSpace(part.Position + " " + part.Title)
				if artist := discogsByline(part.Artists); artist != "" {
					desc += " · " + artist
				}
				t["DISCOGS_SUBTRACKS"] = append(t["DISCOGS_SUBTRACKS"], desc)
			}
		}
		disc := 1
		pos := row.position
		if left, right, ok := strings.Cut(pos, "-"); ok {
			if d, err := strconv.Atoi(strings.TrimPrefix(strings.ToUpper(left), "CD")); err == nil && d >= 1 && d <= 2000 {
				disc = d
				pos = right
			}
		}
		totals[disc]++
		num, err := strconv.Atoi(pos)
		if err != nil || num <= 0 || num > 2000 {
			num = totals[disc]
		}
		numeric(t, "TRACKNUMBER", num)
		numeric(t, "DISCNUMBER", disc)
		discs = append(discs, disc)
		maxDisc = max(disc, maxDisc)
		out = append(out, x)
	}
	for i, x := range out {
		numeric(x.Tags, "TRACKTOTAL", totals[discs[i]])
		numeric(x.Tags, "DISCTOTAL", maxDisc)
	}
	return out, nil
}
