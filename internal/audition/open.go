// Package audition opens local audio using the same seekable decoders for the
// library, standalone lyrics and loop playback. No external player is required.
package audition

import (
	"os"

	"meikotag/internal/media"

	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/aiff"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/vorbis"
)

func Open(path, format string) (*audio.Player, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	var d audio.Decoder
	switch format {
	case "AU", "SND", "CAF", "WAV", "WAVE", "BWF", "RIFX", "RF64", "BW64", "W64":
		d, err = media.OpenPCM(f)
	case "MKA", "WEBM", "WEBA":
		d, err = openMatroska(f)
	default:
		if media.StudioPCM(format) {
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
