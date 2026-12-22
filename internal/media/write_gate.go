package media

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Bound the number of simultaneous file copies, verification reads and syncs.
// A claim owns both the original path and its deterministic .bak sibling.
const maxFileWrites = 3

type writeClaim struct {
	path       string
	file       os.FileInfo
	withBackup bool
	backupOnce sync.Once
	backup     os.FileInfo
}

// Comparing two writers is the only reason to look up a backup here.
// replaceVerified and Restore still recheck the actual backup before use.
func (w *writeClaim) backupInfo() os.FileInfo {
	if w.withBackup {
		w.backupOnce.Do(func() { w.backup, _ = os.Lstat(backupPath(w.path)) })
	}
	return w.backup
}

type writeGate struct {
	mu      sync.Mutex
	active  [maxFileWrites]*writeClaim
	changed chan struct{}
}

var writes writeGate

func (w *writeClaim) conflicts(other *writeClaim) bool {
	// Path identity survives replacement. File identity also catches hard
	// links, short names and paths through an aliased parent directory.
	if strings.EqualFold(w.path, other.path) || os.SameFile(w.file, other.file) {
		return true
	}
	a, b := w.backupInfo(), other.backupInfo()
	return a != nil && (os.SameFile(a, other.file) || b != nil && os.SameFile(a, b)) ||
		b != nil && os.SameFile(w.file, b)
}

func (g *writeGate) acquire(ctx context.Context, path string, backup bool) (*writeClaim, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fi, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		w := &writeClaim{path: abs, file: fi, withBackup: backup}
		// Windows loads file IDs lazily. Compare against a snapshot so a
		// slow filesystem cannot hold the gate while resolving aliases.
		g.mu.Lock()
		active := g.active
		g.mu.Unlock()
		slot := -1
		for i, other := range active {
			if other == nil {
				slot = i
			} else if w.conflicts(other) {
				slot = -1
				break
			}
		}
		g.mu.Lock()
		if active != g.active {
			g.mu.Unlock()
			continue
		}
		if slot >= 0 {
			g.active[slot] = w
			g.mu.Unlock()
			return w, nil
		}
		if g.changed == nil {
			g.changed = make(chan struct{})
		}
		changed := g.changed
		g.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-changed:
			// The previous writer may have replaced either file. Refresh
			// identities before retrying and check stamps under the claim.
		}
	}
}

func (g *writeGate) release(w *writeClaim) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for i, other := range g.active {
		if other == w {
			g.active[i] = nil
			if g.changed != nil {
				close(g.changed)
				g.changed = nil
			}
			return
		}
	}
}
