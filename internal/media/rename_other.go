//go:build !windows

package media

import (
	"os"

	"meikotag/internal/filemove"
)

func renameMedia(from, to string) error { return os.Rename(from, to) }

func pinStaged(path string) (*os.File, error) { return os.Open(path) }
func publishNew(from, to string) error        { return filemove.New(from, to) }
