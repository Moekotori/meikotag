package match

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
)

type RecordingHit struct {
	Candidate
	Similarity float64
}

func acoustIDKey(input string) string {
	if strings.TrimSpace(input) == "" {
		input = os.Getenv("MEIKOTAG_ACOUSTID_KEY")
	}
	return strings.TrimSpace(input)
}
func HasAcoustIDKey(input string) bool {
	key := acoustIDKey(input)
	return key != "" && len(key) <= 512 && !strings.ContainsAny(key, "\r\n\x00")
}

// FingerprintLookup is lookup-only. Even valid fingerprints are never sent
// to a submission endpoint or the normal GET cache.
func (c *Client) FingerprintLookup(ctx context.Context, key, fingerprint string, seconds int) ([]RecordingHit, error) {
	if !HasAcoustIDKey(key) {
		return nil, errors.New("请输入 AcoustID 应用密钥")
	}
	if seconds < 3 || seconds > 7*24*3600 || len(fingerprint) < 9 || len(fingerprint) > 64<<10 || strings.IndexFunc(fingerprint, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '=')
	}) >= 0 {
		return nil, errors.New("时长或指纹无效")
	}
	data := url.Values{"client": {acoustIDKey(key)}, "duration": {strconv.Itoa(seconds)}, "fingerprint": {fingerprint}, "meta": {"recordings"}, "format": {"json"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.acoustid.org/v2/lookup", strings.NewReader(data.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	type recordingResult struct {
		ID         string
		Score      float64
		Recordings []struct {
			ID, Title string
			Duration  float64
			Artists   []struct{ Name, ID, Joinphrase string }
		}
	}
	var reply struct {
		Status  string
		Results []recordingResult
	}
	if err := c.privateJSON(ctx, req, &reply); err != nil {
		return nil, err
	}
	if reply.Status != "ok" {
		return nil, errors.New("AcoustID 查询失败，请检查密钥和网络")
	}
	slices.SortStableFunc(reply.Results, func(a, b recordingResult) int { return cmp.Compare(b.Score, a.Score) })
	var out []RecordingHit
	seen := map[string]bool{}
	for _, group := range reply.Results {
		if group.Score < 0 || group.Score > 1 {
			continue
		}
		for _, rec := range group.Recordings {
			if !releaseID.MatchString(rec.ID) || seen[rec.ID] {
				continue
			}
			seen[rec.ID] = true
			var names strings.Builder
			var artists []string
			for i, a := range rec.Artists {
				if i > 0 {
					join := rec.Artists[i-1].Joinphrase
					if join == "" {
						join = " / "
					}
					names.WriteString(join)
				}
				names.WriteString(a.Name)
				if releaseID.MatchString(a.ID) {
					artists = distinct(artists, a.ID)
				}
			}
			item := newCandidate("AcoustID", rec.ID, rec.Title, names.String(), "", int64(rec.Duration*1000))
			if len(artists) != 0 {
				item.Tags["MUSICBRAINZ_ARTISTID"] = artists
			}
			set(item.Tags, "MUSICBRAINZ_TRACKID", rec.ID)
			if releaseID.MatchString(group.ID) {
				set(item.Tags, "ACOUSTID_ID", group.ID)
			}
			item.IDs = EditionOf(item.Tags)
			out = append(out, RecordingHit{Candidate: item, Similarity: group.Score})
			if len(out) >= 150 {
				return out, nil
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("没有可确认的 MusicBrainz 录音")
	}
	return out, nil
}

// RecordingReleases pages the exact recording's releases, independently of
// the recording score. The edition remains a manual choice.
func (c *Client) RecordingReleases(ctx context.Context, id string, offset int) ([]Album, int, error) {
	if !releaseID.MatchString(id) || offset < 0 || offset > 100000 {
		return nil, 0, errors.New("录音编号或页码无效")
	}
	path := queryURL("https://musicbrainz.org/ws/2/release", map[string]string{"recording": id, "inc": "artist-credits labels media release-groups", "limit": "50", "offset": strconv.Itoa(offset), "fmt": "json"})
	var reply struct {
		Releases []mbRelease
		Count    int `json:"release-count"`
	}
	if err := c.json(context.WithValue(ctx, albumRequest{}, true), path, &reply); err != nil {
		return nil, 0, err
	}
	var out []Album
	for _, v := range reply.Releases {
		if releaseID.MatchString(v.ID) && v.Title != "" {
			out = append(out, v.album())
		}
	}
	next := offset + len(reply.Releases)
	if next >= reply.Count || len(reply.Releases) == 0 {
		next = 0
	}
	return out, next, nil
}
