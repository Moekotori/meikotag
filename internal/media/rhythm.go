package media

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var ErrRhythmGame = errors.New("已跳过音游文件夹，保护游戏音频")

// Match whole directory names only. A song title or an OST album containing
// the name of a game is not evidence that the game owns the file.
func RhythmDirName(name string) bool {
	switch strings.ToLower(name) {
	case "osu!", "osu", "osu!lazer", "osu!stable", "osulazer", "osu! lazer", "osu!mania",
		"quaver", "malody", "stepmania", "stepmania 5", "stepmania 5.1", "etterna",
		"geometrydash", "geometry dash", "bms", "beatoraja", "lunaticrave2", "lr2",
		"beat saber", "beatsaber", "sound voltex", "k-shoot mania", "unnamed sdvx clone",
		"taiko", "taikojiro", "tjaplayer3", "opentaiko", "adofai", "a dance of fire and ice",
		"clone hero", "yarg", "phigros", "muse dash", "musedash", "maimai", "chunithm",
		"sdvx", "beatmania iidx", "音游", "音游谱面":
		return true
	}
	return false
}

func RhythmPath(dir string) bool {
	for {
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		if RhythmDirName(filepath.Base(dir)) {
			return true
		}
		dir = parent
	}
}

func RhythmMarker(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".osu", ".osb", ".qua", ".mc", ".sm", ".ssc", ".dwi", ".tja", ".ksh",
		".bms", ".bme", ".bml", ".pms", ".bmson", ".adofai", ".sus", ".chart":
		return true
	case ".db", ".realm", ".dat", ".ini", ".txt":
		switch strings.ToLower(name) {
		case "osu!.db", "client.realm", "info.dat", "song.ini", "maidata.txt", "ccgamemanager.dat":
			return true
		}
	}
	return false
}

// Check the rest of an open directory without retaining the full listing.
func CheckRhythmMarkers(ctx context.Context, dir *os.File) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		names, err := dir.Readdirnames(256)
		for _, name := range names {
			if RhythmMarker(name) {
				return ErrRhythmGame
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// RhythmFolders is scoped to one import or completion job. Adjacent tracks
// share the directory check, including when workers run concurrently.
type RhythmFolders struct {
	mu      sync.Mutex
	checked map[string]error
	pending map[string]chan struct{}
}

func (f *RhythmFolders) Check(ctx context.Context, dir string) error {
	if RhythmPath(dir) {
		return ErrRhythmGame
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil
		}
		if err := f.checkOne(ctx, dir); err != nil {
			return err
		}
		dir = parent
	}
}

// Share an active directory scan without serializing unrelated folders.
// Waiters can leave independently, and a canceled scan is never cached.
func (f *RhythmFolders) checkOne(ctx context.Context, dir string) error {
	for {
		f.mu.Lock()
		if err, ok := f.checked[dir]; ok {
			f.mu.Unlock()
			return err
		}
		if ready := f.pending[dir]; ready != nil {
			f.mu.Unlock()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ready:
				continue
			}
		}
		if f.pending == nil {
			f.pending = make(map[string]chan struct{})
			f.checked = make(map[string]error)
		}
		ready := make(chan struct{})
		f.pending[dir] = ready
		f.mu.Unlock()

		d, err := os.Open(dir)
		if err == nil {
			err = CheckRhythmMarkers(ctx, d)
			d.Close()
		}
		f.mu.Lock()
		if err == nil || errors.Is(err, ErrRhythmGame) {
			if len(f.checked) >= 1024 {
				clear(f.checked)
			}
			f.checked[dir] = err
		}
		delete(f.pending, dir)
		close(ready)
		f.mu.Unlock()
		return err
	}
}
