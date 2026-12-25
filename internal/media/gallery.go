package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	MaxPictures     = 32
	MaxPictureBytes = 32 << 20
)

var errGallery = errors.New("无法完整识别内嵌图片，已停止多图编辑")

// Pictures are read on demand. Data and original frames are immutable and
// can be shared between the gallery, draft history, and save preview.
type Picture struct {
	Kind        byte
	Description string
	Data        []byte
	origin      string
	raw         []byte
	version     byte // 0 is a FLAC PICTURE payload, 3/4 a complete ID3 frame
}
type PictureList []Picture

func (r Record) CanManagePictures() bool { return r.flac || r.nativeMP3 || isChunked(r.Format) }
func (ps PictureList) MainIndex() int {
	if len(ps) == 0 {
		return -1
	}
	for i, p := range ps {
		if p.Kind == 3 {
			return i
		}
	}
	return 0
}
func (p Picture) equal(other Picture) bool {
	return p.Kind == other.Kind && p.Description == other.Description && bytes.Equal(p.Data, other.Data)
}
func (ps PictureList) Equal(other PictureList) bool {
	return (ps == nil) == (other == nil) && slices.EqualFunc(ps, other, Picture.equal)
}
func (ps PictureList) Patch() Patch {
	if ps == nil {
		ps = PictureList{}
	}
	p := Patch{ChangeCover: true, Pictures: ps, PictureBase: ps.Origin()}
	if i := ps.MainIndex(); i >= 0 {
		p.Cover = ps[i].Data
	}
	return p
}
func (ps PictureList) ReplaceMain(data []byte) PictureList {
	out := append(PictureList{}, ps...)
	i := out.MainIndex()
	if len(data) == 0 {
		if i >= 0 {
			out = slices.Delete(out, i, i+1)
		}
	} else if i < 0 {
		out = append(out, Picture{Kind: 3, Data: data})
	} else {
		out[i] = Picture{Kind: out[i].Kind, Description: out[i].Description, Data: data}
	}
	return out
}

func (ps PictureList) Validate() error {
	if len(ps) > MaxPictures {
		return errors.New("每首最多管理 32 张图片")
	}
	n := 0
	for i, p := range ps {
		if p.Kind > 20 || !utf8.ValidString(p.Description) || strings.ContainsAny(p.Description, "\x00\r\n") || len(p.Description) > 4096 {
			return fmt.Errorf("第 %d 张图片的类型或描述无效", i+1)
		}
		n += len(p.Data)
		if n > MaxPictureBytes {
			return errors.New("本曲图片合计超过 32 MiB")
		}
		if _, err := CheckCover(p.Data); err != nil {
			return fmt.Errorf("第 %d 张图片 · %w", i+1, err)
		}
	}
	return nil
}

func readAPIC(frame []byte, version byte) (Picture, error) {
	if len(frame) < 15 || frame[9] != 0 || frame[10] > 3 {
		return Picture{}, errGallery
	}
	mime, rest, ok := bytes.Cut(frame[11:], []byte{0})
	if !ok || len(rest) < 2 || string(mime) == "-->" {
		return Picture{}, errGallery
	}
	desc, data := splitText(frame[10], rest[1:])
	if len(data) == 0 {
		return Picture{}, errGallery
	}
	return Picture{Kind: rest[0], Description: desc, Data: data, raw: frame, version: version}, nil
}
func readPictureBlock(b []byte) (Picture, error) {
	data := flacArt(b)
	if len(data) == 0 || be.Uint32(b) > 20 {
		return Picture{}, errGallery
	}
	i := 8 + int(be.Uint32(b[4:]))
	end := i + 4 + int(be.Uint32(b[i:]))
	if end+20+len(data) != len(b) || string(b[8:i]) == "-->" {
		return Picture{}, errGallery
	}
	return Picture{Kind: byte(be.Uint32(b)), Description: string(b[i+4 : end]), Data: data, raw: b}, nil
}

// Use only native formats with known picture order and type semantics.
// Never turn a partial or stale read into an apparently empty gallery.
func ReadPictures(ctx context.Context, r Record) (PictureList, error) {
	if !r.CanManagePictures() {
		return nil, errors.New("当前容器仅支持主图编辑")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := sameFile(r.Path, r.Stamp); err != nil {
		return nil, err
	}
	f, err := os.Open(r.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	ps := PictureList{}
	if r.flac {
		ps, err = readFLACGallery(ctx, f, r.Size)
	} else {
		copy := Record{Summary: Summary{Format: r.Format, Path: r.Path, Stamp: r.Stamp}, Tags: Tags{}}
		l := layout{src: f, r: &copy, full: true}
		if r.nativeMP3 {
			err = l.mp3()
		} else {
			err = l.inspect()
		}
		if err == nil && l.tag.unsafe {
			return nil, errGallery
		}
		for _, frame := range l.tag.frames {
			if err != nil {
				break
			}
			if string(frame.raw[:4]) != "APIC" {
				continue
			}
			if len(ps) >= MaxPictures {
				return nil, errGallery
			}
			var p Picture
			p, err = readAPIC(frame.raw, l.tag.version)
			ps = append(ps, p)
		}
	}
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = ps.Validate(); err != nil {
		return nil, err
	}
	if r.HasCover != (len(ps) > 0) || !r.SameCover(ps.Patch().Cover) {
		return nil, errGallery
	}
	if err = sameFile(r.Path, r.Stamp); err != nil {
		return nil, err
	}
	base := ps.versionDigest()
	for i := range ps {
		ps[i].origin = base
	}
	return ps, nil
}

// Origin follows pictures through edits and reordering. The UI also carries
// it explicitly when it replaces or deletes every image in a gallery.
func (ps PictureList) Origin() string {
	for _, p := range ps {
		if p.origin != "" {
			return p.origin
		}
	}
	return ""
}

func (ps PictureList) versionDigest() string {
	if len(ps) == 0 {
		return ""
	}
	h := sha256.New()
	var head [9]byte
	// The main payload is already bound to Record.Revision. A caller
	// deliberately using a newly verified record may reuse earlier frames.
	primary := ps.MainIndex()
	for i, p := range ps {
		if i == primary {
			p.Data = nil
		}
		head[0] = p.Kind
		binary.LittleEndian.PutUint32(head[1:], uint32(len(p.Description)))
		binary.LittleEndian.PutUint32(head[5:], uint32(len(p.Data)))
		h.Write(head[:])
		h.Write([]byte(p.Description))
		h.Write(p.Data)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Only edits that replace the entire picture list pay for this check.
func checkGallery(ctx context.Context, r Record, expected string) (string, error) {
	if !r.HasCover && expected == "" {
		return "", nil
	}
	pictures, err := ReadPictures(ctx, r)
	if err != nil {
		return "", err
	}
	base := pictures.Origin()
	if expected != "" && base != expected {
		return "", fmt.Errorf("%w · 文件中的图片已变化，请重新核对图集", ErrChanged)
	}
	return base, nil
}

func readFLACGallery(ctx context.Context, f *os.File, size int64) (PictureList, error) {
	ps := PictureList{}
	pos := int64(4)
	budget := int64(MaxPictureBytes + MaxPictures*8192)
	for steps := 0; steps <= 10000; steps++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		h, err := readAt(f, pos, 4)
		if err != nil {
			return nil, err
		}
		n := int64(be.Uint32(h) & 0xffffff)
		pos += 4
		if pos+n > size {
			return nil, errLayout
		}
		switch h[0] & 127 {
		case 6:
			if n > budget || len(ps) >= MaxPictures {
				return nil, errGallery
			}
			budget -= n
			b, err := readAt(f, pos, n)
			if err != nil {
				return nil, err
			}
			p, err := readPictureBlock(b)
			if err != nil {
				return nil, err
			}
			ps = append(ps, p)
		case 4:
			b, err := readAt(f, pos-4, n+4)
			if err != nil {
				return nil, err
			}
			if _, err = editCommentBlock(b, Patch{ChangeCover: true}); err != nil {
				return nil, err
			}
		}
		pos += n
		if h[0]&128 != 0 {
			return ps, nil
		}
	}
	return nil, errLayout
}

func (p Picture) appendAPIC(out *id3Parts, version, enc byte) error {
	if p.version == version && p.raw != nil {
		if old, err := readAPIC(p.raw, version); err == nil && old.equal(p) {
			out.add(p.raw)
			return nil
		}
	}
	mime, err := CheckCover(p.Data)
	if err != nil {
		return err
	}
	if p.Description == "" {
		enc = 0
	}
	desc := encodeText(enc, p.Description, true)
	n := len(mime) + 3 + len(desc) + len(p.Data)
	b := make([]byte, 0, 10+n-len(p.Data))
	b = append(b, "APIC"...)
	if version == 4 {
		b = append(b, syncBytes(n)...)
	} else {
		b = be.AppendUint32(b, uint32(n))
	}
	b = append(b, 0, 0, enc)
	b = append(b, mime...)
	b = append(b, 0, p.Kind)
	b = append(b, desc...)
	out.add(b)
	out.add(p.Data)
	return nil
}

func (p Picture) flacBlock() ([]byte, error) {
	if p.raw != nil && p.version == 0 {
		if old, err := readPictureBlock(p.raw); err == nil && old.equal(p) {
			return flacBlock(6, p.raw)
		}
	}
	mime, cfg, err := CoverInfo(p.Data)
	if err != nil {
		return nil, err
	}
	n := 32 + len(mime) + len(p.Description) + len(p.Data)
	if n > 0xffffff {
		return nil, errors.New("单张 FLAC 图片连同描述需要小于 16 MiB")
	}
	b := make([]byte, 0, n+4)
	b = be.AppendUint32(b, 6<<24|uint32(n))
	b = be.AppendUint32(b, uint32(p.Kind))
	b = be.AppendUint32(b, uint32(len(mime)))
	b = append(b, mime...)
	b = be.AppendUint32(b, uint32(len(p.Description)))
	b = append(b, p.Description...)
	for _, v := range []int{cfg.Width, cfg.Height, 0, 0, len(p.Data)} {
		b = be.AppendUint32(b, uint32(v))
	}
	return append(b, p.Data...), nil
}
