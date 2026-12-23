// Package audition opens local audio using the same seekable decoders for the
// library, standalone lyrics and loop playback. No external player is required.
package audition

import (
	"context"
	"os"

	"meikotag/internal/media"

	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/aiff"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/vorbis"
)

func Open(path, format string) (*audio.Player, error) {
	return openLocal(context.Background(), path, format)
}

func openLocal(ctx context.Context, path, format string) (*audio.Player, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	var d audio.Decoder
	switch format {
	case "QOA", "ADX", "VAG", "KVAG", "APM", "ALP", "TUN", "AUD", "MMF", "SMAF":
		d, err = openBlocks(ctx, f, format)
	case "MSF", "RSD", "IFF", "8SVX", "WAV", "WAVE", "BWF", "W64", "RF64", "BW64", "CAF":
		d, err = media.OpenPCM(f)
		if err != nil {
			d, err = openBlocks(ctx, f, format)
		}
	case "AU", "SND", "RIFX":
		d, err = media.OpenPCM(f)
	case "MKA", "WEBM", "WEBA":
		d, err = openMatroska(f)
	default:
		if media.StudioPCM(format) || media.ExtraPCM(format) {
			d, err = media.OpenPCM(f)
		} else if media.IsPacketOgg(f) {
			d, err = openOgg(f)
		} else {
			player, e := audio.OpenStream(f)
			if e != nil {
				f.Close()
			}
			return player, e
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return audio.NewPlayer(d), nil
}
