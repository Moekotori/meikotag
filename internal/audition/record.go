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
	switch r.Format {
	case "SNSF", "MINISNSF", "QSF", "MINIQSF":
		d, e := preview.OpenConsole(ctx, r.Format, r.Millis, r.StageChip)
		if e != nil {
			return nil, e
		}
		return audio.NewPlayer(d), nil
	}
	if r.SoundProgram() || r.Format == "SID" {
		d, e := preview.OpenChip(ctx, r.Millis, r.StageChip)
		if e != nil {
			return nil, e
		}
		return audio.NewPlayer(d), nil
	}
	var err, voiceErr error
	switch r.Format {
	case "DSS", "DS2":
		if r.Codec != "G.723.1" && r.Codec != "DSS SP VR" {
			if voice, e := preview.OpenDictation(ctx, r.Path); e == nil {
				return audio.NewPlayer(voice), nil
			} else {
				voiceErr = e
			}
		}
	case "LA":
		d, e := preview.OpenLA(ctx, r.Path)
		if e != nil {
			return nil, e
		}
		return audio.NewPlayer(d), nil
	case "OFR", "OFS":
		d, e := preview.OpenFrog(ctx, r.Path)
		if e != nil {
			return nil, e
		}
		return audio.NewPlayer(d), nil
	case media.RawPCM:
		d, e := media.OpenRawPCM(r)
		if e != nil {
			return nil, e
		}
		return audio.NewPlayer(d), nil
	case media.SACD:
		if r.Stream.Size == 0 {
			r, err = media.Read(r.Path)
			if err != nil {
				return nil, err
			}
		}
		if r.Stream.Size == 0 {
			return nil, errors.New("暂时无法读取此 SACD 音频区，可选择参考音频")
		}
		d, e := dsd.OpenDisc(ctx, r.Path, r.Stream, r.Codec == "DST")
		if e != nil {
			return nil, e
		}
		return audio.NewPlayer(d), nil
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
		if r.Codec == "DST" {
			dec, err = dsd.OpenDST(ctx, r.Path, r.Stream)
		} else {
			dec, err = dsd.Open(ctx, r.Path, r.Stream)
		}
		if err == nil {
			return audio.NewPlayer(dec), nil
		}
		if r.Format == media.RawDSD {
			return nil, err
		}
	default:
		var player *audio.Player
		player, err = openLocal(ctx, r.Path, r.Format)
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
	// Match only known stream containers. A file that can reference a
	// program or a library (such as PSF) is never sent to this CLI.
	switch r.Format {
	case "VAG", "XVAG", "AST", "MSF", "RSD", "ADX", "AT3", "AT3P", "ATRAC", "ATRAC3", "AT9", "XMA", "XMA2", "XWMA", "HCA", "FSB",
		"BFSTM", "BCSTM", "BRSTM", "BFWAV", "BCWAV", "BRWAV", "FWAV", "CWAV", "RWAV", "BWAV",
		"ACM", "APM", "AUD", "TUN", "AA3", "OMA":
		if game, e := preview.OpenGame(ctx, r.Path); e == nil {
			return audio.NewPlayer(game), nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	external, err := preview.Open(ctx, r.Path, r.Millis)
	if err == nil {
		err = external.Prime()
		if err != nil {
			external.Close()
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if voiceErr != nil {
			return nil, errors.Join(voiceErr, err)
		}
		if r.CanRenderChip() {
			if chip, e := preview.OpenChip(ctx, r.Millis, r.StageChip); e == nil {
				return audio.NewPlayer(chip), nil
			}
		}
		return nil, err
	}
	return audio.NewPlayer(external), nil
}
