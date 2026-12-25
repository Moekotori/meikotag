// Package media reads cheap library summaries and edits original containers.
// Only a selected track needs a complete set of tags and artwork.
package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"

	"go.senan.xyz/taglib"
	_ "golang.org/x/image/webp"
	"meikotag/internal/boundedfile"
	"meikotag/internal/dsd"
)

const (
	MaxCover = 20 << 20
	MaxText  = 4 << 20
	maxBlock = 48 << 20
)

var Extensions = audioExtensions()

var ErrInvalidAudio = errors.New("未找到有效音频，请检查文件格式或重新获取原文件")

func Supported(path string) bool {
	_, ok := audioTypes[extension(path)]
	return ok
}

func fileFormat(path string) string {
	format := strings.ToUpper(strings.TrimPrefix(filepath.Ext(path), "."))
	switch format {
	case "ADTS":
		return "AAC"
	case "BWF":
		return "WAV"
	case "FLA":
		return "FLAC"
	}
	return format
}

type Tags map[string][]string

func (t Tags) First(k string) string {
	if len(t[k]) == 0 {
		return ""
	}
	return t[k][0]
}
func (t Tags) Copy() Tags {
	c := make(Tags, len(t))
	for k, v := range t {
		c[k] = slices.Clone(v)
	}
	return c
}
func (t Tags) LyricsKeys() []string {
	var keys []string
	for k, vs := range t {
		if IsLyrics(k) && len(vs) > 0 {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}
func IsLyrics(k string) bool {
	k = strings.ToUpper(k)
	if strings.Contains(k, "LYRICIST") || strings.Contains(k, "LYRICS BY") {
		return false
	}
	return strings.Contains(k, "LYRIC") || strings.HasPrefix(k, "USLT") || strings.HasPrefix(k, "SYLT") ||
		slices.Contains([]string{"LRC", "KARAOKE", "TTML", "YRC", "QRC", "KRC", "TRANSLATION", "ROMANIZATION"}, k)
}

// Auxiliary translations, romanization, timing offsets and source backups
// do not by themselves provide a lyric to sing along to.
func IsOriginal(k string) bool {
	k = logicalName(strings.ToUpper(k))
	for _, prefix := range []string{"LYRICS:TRANSLATION:", "LYRICS:ROMANIZATION:", "LYRICS:KANA:", "LYRICS:SOURCE:"} {
		if strings.HasPrefix(k, prefix) {
			return false
		}
	}
	switch k {
	case "LYRICS:TRANSLATION", "LYRICS:ROMANIZATION", "LYRICS:KANA", "LYRICS:SOURCE", "TRANSLATION", "ROMANIZATION", "LYRICS:OFFSET", "LYRICS_OFFSET", "LYRICS_OFFSET_MS", "TRANSLATEDLYRICS", "ROMANIZEDLYRICS", "LYRICS_LANGUAGE", "LYRICS_PROVIDER":
		return false
	}
	return IsLyrics(k)
}
func (t Tags) HasOriginal() bool {
	for k, vs := range t {
		if IsOriginal(k) {
			for _, v := range vs {
				if strings.TrimSpace(v) != "" {
					return true
				}
			}
		}
	}
	return false
}
func KeepOtherLyrics(vs []string, first string) []string {
	var out []string
	if strings.TrimSpace(first) != "" {
		out = []string{first}
	}
	if len(vs) > 1 {
		out = append(out, vs[1:]...)
	}
	return out
}

type Stamp struct{ Size, Modified int64 }
type Summary struct {
	ID                                 int64
	Path, Title, Artist, Album, Format string
	// LibraryTitle is an ECHO display name for otherwise anonymous files.
	// It must never become a physical TITLE tag implicitly.
	LibraryTitle string
	FileKey      string
	CompanionKey string // Identity of a verified .meikotag file, if present.
	Stamp
	Millis              int64
	HasCover, HasLyrics bool
	Rate, Bits, Kbps    int
}

func (s Summary) DisplayTitle() string {
	if s.Title != "" {
		return s.Title
	}
	if s.LibraryTitle != "" {
		return s.LibraryTitle
	}
	return strings.TrimSuffix(filepath.Base(s.Path), filepath.Ext(s.Path))
}

type Record struct {
	Summary
	Stream               dsd.Stream
	Revision             string
	token                string
	discID               string
	identified, fullRead bool
	artDigest            [32]byte
	artEdge              int
	Tags                 Tags
	Codec                string
	Channels             int
	Cover                []byte
	CoverIndex           int
	nativeMP3            bool
	id3Version           byte
	popmCount            int
	performers           []string // original PERFORMER entries, in source order
	flac, oggFLAC        bool
	companion, vgz       bool
	noEmbedded           bool // the detected variant lacks a safe in-file representation
}

func (r Record) SupportsSYLT() bool {
	if isChunked(r.Format) || r.nativeMP3 {
		return true
	}
	return !r.companion && (r.EmbeddedFields() == "ID3" || r.EmbeddedFields() == "RIFF+ID3")
}

type Patch struct {
	Tags        Tags
	ChangeCover bool
	Cover       []byte
	// nil edits only the primary cover. A non-nil list is an explicit gallery edit.
	Pictures    PictureList
	PictureBase string // ordered gallery revision at the start of the edit
	id3Target   byte
}

func (p Patch) Empty() bool {
	return len(p.Tags) == 0 && !p.ChangeCover && p.Pictures == nil && p.id3Target == 0
}
func (p Patch) Validate() error {
	size := 0
	for k, values := range p.Tags {
		if singleIdentifier(k) && len(values) > 1 {
			return fmt.Errorf("%s 存在多个标识，请只保留一个值", k)
		}
		if k == "" || strings.TrimSpace(k) != k || strings.ContainsAny(k, "=\r\n\t\v\x00") || len(k) > 256 || !utf8.ValidString(k) {
			return fmt.Errorf("无效的标签名 %q", k)
		}
		size += len(k)
		for _, v := range values {
			if !utf8.ValidString(v) || strings.ContainsAny(v, "\x00\v") || v == "" {
				return fmt.Errorf("%s 含空值或非法字符，请移除后再保存", k)
			}
			size += len(v)
		}
	}
	if size > MaxText {
		return errors.New("本次标签文字超过 4 MiB")
	}
	if p.Pictures != nil {
		if !p.ChangeCover || !bytes.Equal(p.Cover, p.Pictures.Patch().Cover) {
			return errors.New("图片列表与主封面不一致")
		}
		return p.Pictures.Validate()
	}
	if p.ChangeCover && len(p.Cover) > 0 {
		_, err := CheckCover(p.Cover)
		return err
	}
	return nil
}

func pictureEdge(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	_, cfg, err := CoverInfo(data)
	if err != nil {
		return 0
	}
	return min(cfg.Width, cfg.Height)
}

// CoverDowngrade compares the shorter edge so that a wide, low-resolution
// scan cannot silently replace a higher resolution sleeve.
func (r Record) CoverDowngrade(next []byte) bool {
	if !r.HasCover || len(next) == 0 {
		return false
	}
	old := r.artEdge
	if len(r.Cover) != 0 {
		old = pictureEdge(r.Cover)
	}
	return old > pictureEdge(next)
}

func CheckCover(data []byte) (string, error) {
	kind, _, err := CoverInfo(data)
	return kind, err
}
func CoverInfo(data []byte) (string, image.Config, error) {
	if len(data) > MaxCover {
		return "", image.Config{}, errors.New("封面大小超过 20 MiB")
	}
	c, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || c.Width <= 0 || c.Height <= 0 || c.Width > 20000 || c.Height > 20000 || int64(c.Width)*int64(c.Height) > 45_000_000 {
		return "", image.Config{}, errors.New("无法识别图片或分辨率过大，请选择 JPG、PNG、WebP 或 GIF 封面")
	}
	return "image/" + kind, c, nil
}
func LoadCover(path string) ([]byte, error) {
	b, err := boundedfile.Read(context.Background(), path, MaxCover)
	if errors.Is(err, boundedfile.ErrTooLarge) {
		return nil, errors.New("封面大小超过 20 MiB")
	}
	if err != nil {
		return nil, err
	}
	_, err = CheckCover(b)
	return b, err
}
func FileStamp(path string) (Stamp, error) {
	return regularStamp(os.Stat(path))
}
func regularStamp(fi os.FileInfo, err error) (Stamp, error) {
	if err != nil {
		return Stamp{}, err
	}
	if !fi.Mode().IsRegular() {
		return Stamp{}, errors.New("不是普通文件")
	}
	return Stamp{fi.Size(), fi.ModTime().UnixNano()}, nil
}

func Probe(path string) (Summary, error) {
	r, err := read(path, false)
	return r.Summary, err
}
func Read(path string) (Record, error) { return read(path, true) }

// ReadCover is the list path. The generic backend has independent entry
// points for tags, properties and pictures. Skip tag parsing for thumbnails.
func ReadCover(path string) ([]byte, error) {
	format := fileFormat(path)
	if format != "DSF" && MayHaveCompanion(path) {
		r, err := Read(path)
		return r.Cover, err
	}
	if format == "CAF" {
		return nil, nil
	}
	if isChunked(format) || format == "MP3" || format == "FLAC" {
		if data, err := listPicture(path, format); err == nil {
			return data, nil
		}
	}
	if isChunked(format) || matroska(format) || format == "TAK" || format == "FLAC" || mpegAudio(format) || ((format == "OGG" || format == "OGA") && detectOggFLAC(path)) {
		r, err := Read(path)
		return r.Cover, err
	}
	if !Supported(path) {
		return nil, errLayout
	}
	prop, err := taglib.ReadProperties(path)
	if err != nil || len(prop.Images) == 0 {
		return nil, err
	}
	index := 0
	for i, img := range prop.Images {
		if strings.EqualFold(img.Type, "Front Cover") {
			index = i
			break
		}
	}
	return taglib.ReadImageOptions(path, index)
}

func mpegAudio(format string) bool {
	return format == "MP3" || format == "MP1" || format == "MP2" || format == "MPA" || format == "MPGA"
}

func read(path string, full bool) (Record, error) { return readAs(path, path, full) }
func readAs(path, original string, full bool) (Record, error) {
	return readSource(path, original, full, nil)
}

// A staged native file is already pinned by the writer. Read that exact
// handle without reopening its pathname. Ownership stays with the caller.
func readSource(path, original string, full bool, src *os.File) (r Record, err error) {
	r.fullRead = full
	r.Path, r.Format = path, fileFormat(original)
	// Native readers use the same handle for the stamp and the bytes.
	// Keep the path check for other backends and before opening a
	// possible FIFO on Unix. Save still rechecks the path before commit.
	extra, supported := audioTypes[extension(original)]
	native := extra != nil || r.Format == "ISO" || isChunked(r.Format) || mpegAudio(r.Format) || matroska(r.Format) || r.Format == "FLAC" || r.Format == "TAK" || r.Format == "CAF"
	if !native || runtime.GOOS != "windows" {
		r.Stamp, err = FileStamp(path)
	}
	if native && err == nil {
		if src == nil {
			src, err = os.Open(path)
			if err != nil {
				return r, err
			}
			defer src.Close()
		}
		r.identify(src)
		r.Stamp, err = regularStamp(src.Stat())
	}
	if err != nil {
		return r, err
	}
	r.Tags = make(Tags)
	if !supported {
		return r, errors.New("不支持的音频格式")
	}
	if r.Size < 10 {
		return r, ErrInvalidAudio
	}
	if extra != nil {
		if err = r.readExtra(src, extra, full, TagPath(path)); err == nil {
			r.finishRead(full)
		}
		return r, err
	}
	switch r.Format {
	case "3GA", "3GP", "3G2":
		if err = checkMobileAudio(&r); err == nil {
			err = genericRead(&r, full)
		}
	case "ISO":
		err = r.readDisc(src, full, TagPath(r.Path))
	case "WAV", "WAVE", "RIFX", "RF64", "BW64", "W64", "DSF", "DFF", "DSD", "DSDIFF", "AAC", "AIF", "AIFF", "AIFC":
		l := layout{src: src, r: &r, full: full}
		err = l.inspect()
	case "TAK":
		err = readTAK(src, &r, full)
	case "CAF":
		err = readCAF(src, &r, full)
	case "MKA", "WEBM", "WEBA":
		_, err = inspectMK(src, &r, full)
	case "OGA", "OGG":
		if detectOggFLAC(r.Path) {
			err = readOggFLAC(&r, full)
		} else {
			err = genericRead(&r, full)
		}
	case "MP3", "MP1", "MP2", "MPA", "MPGA":
		if full {
			l := layout{src: src, r: &r, full: true}
			err = l.mp3()
			r.nativeMP3 = err == nil
		} else {
			err = scanMPEG(src, &r, scanSummary)
		}
		if errors.Is(err, ErrInvalidAudio) {
			return r, err
		}
		if err != nil {
			r.Cover = nil
			r.HasLyrics = false
			r.HasCover = false
			err = genericRead(&r, full)
		}
	case "FLAC":
		err = flacBlocks(src, &r, full, false)
		if err != nil {
			if strings.EqualFold(filepath.Ext(path), ".fla") {
				return r, err
			}
			err = genericRead(&r, full)
		} else {
			r.flac = true
		}
	default:
		err = genericRead(&r, full)
	}
	if err != nil {
		return r, err
	}
	r.finishRead(full)
	return r, nil
}
func (r *Record) finishRead(full bool) {
	r.Stream.Rate, r.Stream.Channels = r.Rate, r.Channels
	r.Title = r.Tags.First("TITLE")
	r.Artist = strings.Join(r.Tags["ARTIST"], " / ")
	r.Album = r.Tags.First("ALBUM")
	if !r.identified {
		if f, e := os.Open(r.Path); e == nil {
			r.identify(f)
			f.Close()
		}
	}
	if full {
		r.HasLyrics = r.Tags.HasOriginal()
		r.Revision = metadataRevision(*r)
	} else if r.Tags.HasOriginal() {
		r.HasLyrics = true
	}
	if r.Kbps == 0 && r.Millis > 0 {
		r.Kbps = int(r.Size * 8 / r.Millis)
	}
}

func genericRead(r *Record, full bool) error {
	tags, err := taglib.ReadTags(r.Path)
	if err != nil {
		return fmt.Errorf("无法读取 %s 标签 · %w", r.Format, err)
	}
	r.Tags = Tags(tags)
	if full && (vorbisComments(r.Format) || isMP4(r.Format)) {
		r.performers = r.Tags["PERFORMER"]
	}
	if vorbisComments(r.Format) {
		r.Tags.unpackComments()
	}
	if isMP4(r.Format) {
		r.Tags = mp4Fields(r.Tags, false)
		r.Tags.unpackNumbers()
	}
	if isASF(r.Format) {
		readASFAux(r)
	}
	prop, err := taglib.ReadProperties(r.Path)
	if err != nil {
		return err
	}
	// FileRef can fall back to a different container by content. Do not
	// apply MP4 field aliases or MPEG edits to unrelated renamed files.
	switch r.Format {
	case "ALAC", "M4R", "MP4A", "3GA", "3GP", "3G2":
		if prop.Format != "mp4" || prop.SampleRate == 0 {
			return errLayout
		}
	case "MP3", "MP1", "MP2", "MPA", "MPGA":
		// TagLib can return a tag-only MPEG file with no audio properties.
		if prop.Format != "mpeg" || prop.SampleRate == 0 || prop.Channels == 0 {
			return ErrInvalidAudio
		}
	case "VORBIS":
		if prop.InnerCodec != "vorbis" || prop.SampleRate == 0 {
			return errLayout
		}
	}
	r.Millis = prop.Length.Milliseconds()
	r.Rate, r.Bits, r.Channels, r.Kbps = int(prop.SampleRate), int(prop.BitDepth), int(prop.Channels), int(prop.BitRate)
	r.Codec = strings.ToUpper(prop.InnerCodec)
	r.HasCover = len(prop.Images) > 0
	if full && r.HasCover {
		for i, p := range prop.Images {
			if strings.EqualFold(p.Type, "Front Cover") {
				r.CoverIndex = i
				break
			}
		}
		if b, e := taglib.ReadImageOptions(r.Path, r.CoverIndex); e == nil && len(b) <= MaxCover {
			r.Cover = b
		}
	}
	return nil
}

func genericWrite(ctx context.Context, path string, old Record, p Patch) error {
	var extra Tags
	if vorbisComments(old.Format) {
		var err error
		p.Tags, err = commentEdits(old.Tags, p.Tags, true, old.performers)
		if err != nil {
			return err
		}
	}
	if isASF(old.Format) {
		p.Tags, extra = asfPatches(old, p.Tags)
	}
	var original mp4Index
	if isMP4(old.Format) {
		fields, err := commentPerformerEdits(old.Tags, p.Tags, old.performers)
		if err != nil {
			return err
		}
		packed, err := packedNumbers(old.Tags, fields, true)
		if err != nil {
			return err
		}
		p.Tags = mp4Fields(packed, true)
		original, err = snapshotApple(path, p.Tags)
		if err != nil {
			return err
		}
	}
	if len(p.Tags) > 0 || len(extra) > 0 {
		if err := taglib.WriteTags(path, map[string][]string(p.Tags), 0); err != nil {
			return err
		}
	}
	if p.ChangeCover {
		b := p.Cover
		if len(b) == 0 {
			b = nil
		}
		if err := taglib.WriteImageOptions(path, b, old.CoverIndex, "Front Cover", "", ""); err != nil {
			return err
		}
	}
	if isMP4(old.Format) {
		return reconcileApple(ctx, path, original, p.Tags, true)
	}
	if isASF(old.Format) {
		return writeASFAux(ctx, path, extra)
	}
	return nil
}
