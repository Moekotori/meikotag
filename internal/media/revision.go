package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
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
	if r.discID != "" {
		io.WriteString(h, r.discID)
	}
	keys := slices.Sorted(maps.Keys(r.Tags))
	size(len(keys))
	for _, k := range keys {
		size(len(k))
		io.WriteString(h, k)
		size(len(r.Tags[k]))
		for _, v := range r.Tags[k] {
			size(len(v))
			io.WriteString(h, v)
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
	if old.Revision == current.Revision && old.Stamp == current.Stamp {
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
	if len(r.Cover) > 128<<10 {
		r.artDigest = sha256.Sum256(r.Cover)
		r.Cover = nil
	}
}
func (r Record) SameCover(b []byte) bool {
	if r.artDigest != [32]byte{} {
		return sha256.Sum256(b) == r.artDigest
	}
	return bytes.Equal(r.Cover, b)
}
