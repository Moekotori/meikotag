package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
)

func (r *Record) identify(f *os.File) {
	r.identified = true
	if r.fullRead {
		r.FileKey, r.token = keyAndToken(f)
	} else {
		r.FileKey = fileKey(f)
	}
}

func (r Record) CacheToken() string     { return r.token }
func SameToken(path, token string) bool { return token != "" && fileToken(path) == token }

// A stable signature of the editable metadata. Never hash the audio stream.
// Track ordering in a tag map is immaterial, ordering of repeated values is not.
func metadataRevision(r Record) string {
	h := sha256.New()
	var b [8]byte
	size := func(n int) { binary.LittleEndian.PutUint64(b[:], uint64(n)); h.Write(b[:]) }
	// io.WriteString on a hash converts the whole lyric to a temporary []byte.
	// Keep the byte stream identical while bounding the conversion buffer.
	var buf [4096]byte
	writeText := func(s string) {
		for len(s) > 0 {
			n := copy(buf[:], s)
			h.Write(buf[:n])
			s = s[n:]
		}
	}
	if r.discID != "" {
		writeText(r.discID)
	}
	keys := slices.Sorted(maps.Keys(r.Tags))
	size(len(keys))
	for _, k := range keys {
		size(len(k))
		writeText(k)
		size(len(r.Tags[k]))
		for _, v := range r.Tags[k] {
			size(len(v))
			writeText(v)
		}
	}
	size(len(r.Cover))
	h.Write(r.Cover)
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// On volumes exposing a change counter we can avoid parsing unchanged
// artwork again. A missing token always takes the portable metadata path.
func checkRevision(old Record) error {
	if old.Revision == "" {
		return ErrChanged
	}
	if old.token != "" && old.token == fileToken(old.Path) {
		return nil
	}
	current, err := Read(old.Path)
	if err != nil {
		return err
	}
	// A same-size copy can have identical tags and a restored mtime but
	// different audio. Hard-linked backups deliberately lack a unique key.
	if old.FileKey != "" && current.FileKey != "" && old.FileKey != current.FileKey {
		return ErrChanged
	}
	if old.Revision == current.Revision && old.Stamp == current.Stamp && old.companion == current.companion && old.Format == current.Format {
		return nil
	}
	for _, k := range slices.Sorted(maps.Keys(old.Tags)) {
		if !slices.Equal(old.Tags[k], current.Tags[k]) {
			short := func(t Tags) string {
				v := strings.Join(t[k], " / ")
				if len(v) > 150 {
					return fmt.Sprintf("%.45s…", v)
				}
				if v == "" {
					return "空"
				}
				return v
			}
			return fmt.Errorf("%w · %s 原值「%s」  磁盘「%s」", ErrChanged, k, short(old.Tags), short(current.Tags))
		}
	}
	return ErrChanged
}

// Do not keep one large embedded picture per in-flight network request.
// The digest is used only for equality; the writer preserves the original
// picture in the container until a replacement is explicitly requested.
func (r *Record) CompactArtwork() {
	if len(r.Cover) > 0 {
		r.artEdge = pictureEdge(r.Cover)
		r.artDigest = sha256.Sum256(r.Cover)
		r.Cover = nil
	}
}
func (r Record) SameCover(b []byte) bool {
	if len(r.Cover) == 0 && r.HasCover && r.artDigest != [32]byte{} {
		return sha256.Sum256(b) == r.artDigest
	}
	return bytes.Equal(r.Cover, b)
}

// MoveIdentity serializes a filesystem identity for a paused rename. Binary
// file IDs are encoded before saving as JSON. Empty means that only a live
// os.SameFile comparison is safe on this volume.
func MoveIdentity(path string, observed os.FileInfo) (string, error) {
	_, version, err := MoveKeys(path, observed)
	return version, err
}

// MoveKeys also returns the stable file key. An intra-volume rename can
// change the version on Windows, but preserves the underlying file key.
func MoveKeys(path string, observed os.FileInfo) (string, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	// Lstat on Windows obtains the file ID lazily. Materialize and verify it
	// before the old pathname goes away so rollback can compare the moved file.
	info, e := f.Stat()
	if e != nil {
		return "", "", e
	}
	if !os.SameFile(info, observed) || observed.Size() != info.Size() || !observed.ModTime().Equal(info.ModTime()) {
		return "", "", ErrChanged
	}
	key, token := keyAndToken(f)
	if token != "" {
		return key, hex.EncodeToString([]byte(token)), nil
	}
	if key == "" {
		return "", "", nil
	}
	return key, fmt.Sprintf("%x/%d/%d", key, info.Size(), info.ModTime().UnixNano()), nil
}
