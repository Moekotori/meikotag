package library

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func aliasWaveFixture() []byte {
	audio := append([]byte("RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x40\x1f\x00\x00\x80\x3e\x00\x00\x02\x00\x10\x00data\x80\x3e\x00\x00"), make([]byte, 16000)...)
	binary.LittleEndian.PutUint32(audio[4:], uint32(len(audio)-8))
	return audio
}

func TestMovedMissingAndReturn(t *testing.T) {
	dir := t.TempDir()
	s := newStore(t)
	audio := aliasWaveFixture()
	first, last := filepath.Join(dir, "old.wav"), filepath.Join(dir, "new.wav")
	if err := os.WriteFile(first, audio, 0600); err != nil {
		t.Fatal(err)
	}
	scan := func() Progress {
		p, e := s.Scan(t.Context(), []string{dir}, nil)
		if e != nil {
			t.Fatal(e)
		}
		return p
	}
	id := scan().FirstID
	if err := os.Rename(first, last); err != nil {
		t.Fatal(err)
	}
	second := scan()
	list, err := s.Query(t.Context(), Query{})
	if err != nil || list.IDs.Len() != 1 || list.IDs.At(0) != id || second.Moved != 1 {
		t.Fatal(second, list, err)
	}
	if v, e := s.Track(id); e != nil || v.Path != last {
		t.Fatal(v, e)
	}
	if err = os.Rename(last, first+".off"); err != nil {
		t.Fatal(err)
	}
	scan()
	lost, err := s.Query(t.Context(), Query{Filter: "lost"})
	if err != nil || lost.Counts.Lost != 1 || lost.IDs.Len() != 1 || lost.IDs.At(0) != id {
		t.Fatal(lost, err)
	}
	if err = os.Rename(first+".off", last); err != nil {
		t.Fatal(err)
	}
	if _, e := s.Recheck(t.Context(), []int64{id}, nil); e != nil {
		t.Fatal(e)
	}
	if count, _, e := s.Statistics(t.Context()); e != nil || count.Lost != 0 || count.All != 1 {
		t.Fatal(count, e)
	}
}
