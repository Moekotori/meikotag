//go:build linux || darwin

package organize

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestDesktopTransferCase(t *testing.T) {
	a := collectionSong("Mix/Track.wav", "Spring")
	b := collectionSong("mix/Track.wav", "Spring")
	got, err := Transfers(t.Context(), []Song{a, b}, 1)
	if err != nil || len(got) != 1 || got[0].Kind != Reliable {
		t.Fatal(got, err)
	}
}

func TestDesktopFolderCover(t *testing.T) {
	dir := t.TempDir()
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 3, 3))); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "CoVeR.PNG")
	if err := os.WriteFile(path, pic.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, filepath.Join(dir, "cover.jpg")); err != nil {
		t.Fatal(err)
	}
	got, err := FolderCover(t.Context(), filepath.Join(dir, "CD1", "song.wav"))
	if err != nil || got.Path != path || !bytes.Equal(got.Data, pic.Bytes()) {
		t.Fatal(got.Path, err)
	}
}
