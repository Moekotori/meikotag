package lyrics

import "encoding/binary"

// RIFF MIDI wraps one standard MIDI stream. Skip ancillary chunks, including
// their alignment pad, without treating their metadata as lyric events.
func unwrapRMID(data []byte) ([]byte, error) {
	if len(data) < 12 || string(data[8:12]) != "RMID" || int(binary.LittleEndian.Uint32(data[4:])) != len(data)-8 {
		return nil, errMIDI
	}
	var track []byte
	for data = data[12:]; len(data) > 0; {
		if len(data) < 8 {
			return nil, errMIDI
		}
		n := int(binary.LittleEndian.Uint32(data[4:]))
		end := 8 + n + (n & 1)
		if end > len(data) {
			return nil, errMIDI
		}
		if string(data[:4]) == "data" {
			if track != nil || n == 0 {
				return nil, errMIDI
			}
			track = data[8 : 8+n]
		}
		data = data[end:]
	}
	if track == nil {
		return nil, errMIDI
	}
	return track, nil
}
