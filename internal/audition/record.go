package audition

import (
	"context"
	"errors"

	"github.com/egoist/mygo/audio"
	"meikotag/internal/dsd"
	"meikotag/internal/media"
	"meikotag/internal/preview"
)

// Keep the ordinary native path free of external processes. The optional
// decoder is loaded only after a native open failed for selected local audio.
func OpenRecord(ctx context.Context, r media.Record) (*audio.Player, error) {
	if r.SoundProgram() {
		return nil, errors.New("此格式仅支持编辑标签，打轴可选择参考音频")
	}
	var err error
	switch r.Format {
	case media.RawPCM:
		d, e := media.OpenRawPCM(r)
		if e != nil {
			return nil, e
		}
		return audio.NewPlayer(d), nil
	case media.SACD:
		return nil, errors.New("整碟镜像仅支持编辑标签，打轴可选择参考音频")
	case media.RawDSD, "DSF", "DFF":
		if r.Format == media.RawDSD {
			if r.Tags == nil {
				r, err = media.Read(r.Path)
				if err != nil {
					return nil, err
				}
			}
			var layout string
			r.Stream.Rate, r.Stream.Channels, layout, err = media.RawSettings(r.Tags)
			if err != nil {
				return nil, err
			}
			r.Stream.Block, r.Stream.LSB, r.Stream.Size = 1, layout == "LSB", r.Size
		} else if r.Stream.Size == 0 && r.Codec != "DST" {
			r, err = media.Read(r.Path)
			if err != nil {
				return nil, err
			}
		}
		var dec *dsd.Decoder
		dec, err = dsd.Open(ctx, r.Path, r.Stream)
		if err == nil {
			return audio.NewPlayer(dec), nil
		}
		if r.Format == media.RawDSD {
			return nil, err
		}
	default:
		var player *audio.Player
		player, err = Open(r.Path, r.Format)
		if err == nil {
			return player, nil
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if !media.Supported(r.Path) {
		return nil, err
	}
	external, err := preview.Open(ctx, r.Path, r.Millis)
	if err != nil {
		return nil, err
	}
	return audio.NewPlayer(external), nil
}
