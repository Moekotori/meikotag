package library

import (
	"context"
	"meikotag/internal/media"
	"path/filepath"
)

// WalkCollection borrows the scanner's bounded, game-aware enumerator.
// A donor folder must never update the index or relink a missing track.
func WalkCollection(ctx context.Context, root string, visit func(string, error) error) error {
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	files := make(chan candidate, 32)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer close(files)
		_ = enumerate(ctx, root, nil, files, &media.RhythmFolders{})
	}()
	defer func() { cancel(); <-done }()
	for f := range files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := visit(f.path, f.err); err != nil {
			return err
		}
	}
	return ctx.Err()
}
