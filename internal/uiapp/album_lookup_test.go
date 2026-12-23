package uiapp

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"meikotag/internal/match"
	"meikotag/internal/media"
)

type albumFixture struct {
	onlineClient
	release  chan struct{}
	canceled chan struct{}
	cover    []byte
}

func (f albumFixture) Albums(_ context.Context, source, term, region string) ([]match.Album, error) {
	return []match.Album{
		{ID: "1", Source: source, Title: "初版"},
		{ID: "2", Source: source, Title: "再版"},
	}, nil
}

func (f albumFixture) AlbumCover(ctx context.Context, album match.Album) ([]byte, error) {
	if album.ID == "2" {
		return nil, errors.New("missing cover")
	}
	select {
	case <-f.release:
		return f.cover, nil
	case <-ctx.Done():
		close(f.canceled)
		return nil, ctx.Err()
	}
}

func (f albumFixture) AlbumTracks(_ context.Context, album match.Album) ([]match.Candidate, error) {
	return []match.Candidate{{Tags: media.Tags{"TITLE": {"归途"}, "ALBUM": {album.Title}}}}, nil
}

func TestAlbumCoverChoice(t *testing.T) {
	for _, test := range []string{"wait", "skip", "switch"} {
		t.Run(test, func(t *testing.T) {
			a, tt := newTestView(t, tempWave(t))
			eventually(t, tt, func() bool { return a.current.Peek() != nil && !a.querying.Peek() && !a.scanning.Peek() })
			f := albumFixture{release: make(chan struct{}), canceled: make(chan struct{}), cover: solidPreview(t, 64, 115)}
			a.online = f
			a.choices.AlbumArt = true
			tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
			tt.Advance(time.Second)
			clickControl(t, tt, "搜索专辑")
			eventually(t, tt, func() bool { return textSeen(tt, "找到 2 张专辑") })
			tt.Key(ui.Alt, ui.KeyDown)
			tt.Frame()
			if !textSeen(tt, "正在获取封面") {
				t.Fatal(tt.Texts())
			}
			tt.Key(ui.Cmd, ui.KeyEnter)
			tt.Frame()
			if !textSeen(tt, "正在获取封面") || a.plan.Peek() != nil {
				t.Fatal("pairing started before the selected cover was ready")
			}
			album := "初版"
			switch test {
			case "wait":
				close(f.release)
				eventually(t, tt, func() bool { return textSeen(tt, "64 × 64") })
			case "skip":
				clickControl(t, tt, "同时导入封面")
			case "switch":
				album = "再版"
				tt.Key(ui.Alt, ui.KeyDown)
				eventually(t, tt, func() bool { return textSeen(tt, "仅配对曲目") })
			}
			tt.Key(ui.Cmd, ui.KeyEnter)
			eventually(t, tt, func() bool { return a.plan.Peek() != nil })
			o := a.plan.Peek().opt
			if len(o.tracks) != 1 || o.tracks[0].Tags.First("ALBUM") != album {
				t.Fatal("wrong release", o.tracks)
			}
			if test == "wait" {
				if !bytes.Equal(o.cover, f.cover) {
					t.Fatal("lost the selected cover")
				}
			} else {
				if len(o.cover) != 0 {
					t.Fatal("unexpected cover")
				}
				select {
				case <-f.canceled:
				case <-time.After(time.Second):
					t.Fatal("stale request still running")
				}
			}
			if issues := tt.Untracked(); len(issues) > 0 {
				t.Errorf("untracked %.300s", issues)
			}
		})
	}
}
