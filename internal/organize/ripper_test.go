package organize

import (
	"strings"
	"testing"
)

func TestRipperSectors(t *testing.T) {
	log := "Track | Start | Length | Start sector | End sector\r\n     1 | 00:00.00 | 00:01.00 | 0 | 74\r\n     2 | 00:01.00 | 00:01.00 | 75 | 149"
	for _, v := range []string{log, "1+2+300+150+225", strings.ReplaceAll(log, ".", ":")} {
		toc, e := ParseRipperLog(v)
		if e != nil || toc.String() != "1 2 300 150 225" {
			t.Fatal(toc, e)
		}
	}
	for _, v := range []string{strings.Replace(log, "75 |", "76 |", 1), "1 3 300 150 225", "1 2 224 150 225", log + " | Data"} {
		if _, e := ParseRipperLog(v); e == nil {
			t.Fatal(v)
		}
	}
}
func TestCueSegments(t *testing.T) {
	const cue = `FILE "../../outside.flac" WAVE
TRACK 01 AUDIO
 TITLE "A/B"
 INDEX 01 00:00:15
TRACK 02 AUDIO
 TITLE "B"
 INDEX 00 00:01:00
 INDEX 01 00:02:02`
	s, e := ParseCueSheet(cue)
	if e != nil || s.StartMS(0) != 200 || s.StartMS(1) != 2027 {
		t.Fatal(s, e)
	}
	f, e := s.SplitFiles(true)
	if e != nil || len(f) != 3 || f[0].Tags.First("TRACKNUMBER") != "0" || f[2].Tags.First("TRACKTOTAL") != "3" || f[1].Filename != "01 - A_B.flac" || f[2].Frame != 152 {
		t.Fatal(f, e)
	}
	if _, e = s.TOC(2011); e == nil {
		t.Fatal("end before start")
	}
	for _, bad := range []string{cue + "\nFILE x WAVE", strings.Replace(cue, "00:02:02", "00:00:15", 1), strings.Replace(cue, "INDEX 01", "INDEX 00", 1), strings.Replace(cue, "TRACK 02", "TRACK 03", 1)} {
		if _, e = ParseCueSheet(bad); e == nil {
			t.Fatal(bad)
		}
	}
}
