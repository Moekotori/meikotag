package media

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// MaxFileWrites bounds the number of simultaneous file copies, verification reads and syncs.
// A claim covers the source, its independent tag file if used, and the
// backup of the file that will actually be replaced.
const MaxFileWrites = 6

type writeClaim struct {
	path                 string
	file                 os.FileInfo
	withBackup, external bool
	relatedOnce          sync.Once
	backup, companion    os.FileInfo
}

// Only inspect companion and backup identities when writers overlap.
// Replacement and restore still validate the actual files before commit.
func (w *writeClaim) relatedFiles() (os.FileInfo, os.FileInfo) {
	if w.withBackup || w.external {
		w.relatedOnce.Do(func() {
			target := w.path
			if w.external {
				target = TagPath(target)
				w.companion, _ = os.Lstat(target)
			}
			if w.withBackup {
				w.backup, _ = os.Lstat(backupPath(target))
			}
		})
	}
	return w.companion, w.backup
}

type writeGate struct {
	mu      sync.Mutex
	active  [MaxFileWrites]*writeClaim
	changed chan struct{}
}

var writes writeGate

func (w *writeClaim) conflicts(other *writeClaim) bool {
	// Path identity survives replacement. File identity also catches hard
	// links, short names and paths through an aliased parent directory.
	if strings.EqualFold(w.path, other.path) || os.SameFile(w.file, other.file) {
		return true
	}
	side, backup := w.relatedFiles()
	otherSide, otherBackup := other.relatedFiles()
	for i, a := range [...]os.FileInfo{w.file, side, backup} {
		if a == nil {
			continue
		}
		if i != 0 && os.SameFile(a, other.file) ||
			otherSide != nil && os.SameFile(a, otherSide) ||
			otherBackup != nil && os.SameFile(a, otherBackup) {
			return true
		}
	}
	return false
}

func (g *writeGate) acquire(ctx context.Context, path string, backup bool) (*writeClaim, error) {
	return g.acquireFor(ctx, path, backup, false)
}

func (g *writeGate) acquireFor(ctx context.Context, path string, backup, external bool) (*writeClaim, error) {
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
		w := &writeClaim{path: abs, file: fi, withBackup: backup, external: external}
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
