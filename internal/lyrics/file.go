// Package lyrics treats the source as the master copy. Parsing a preview
// never replaces the original text or removes unrecognized timing/markup.
package lyrics

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
)

const MaxBytes = 4 << 20

var textExtensions = strings.Fields("lrc txt ttml elrc yrc qrc krc srt vtt ass ssa trc lrcx snc spl lys lyl lqe ksc awlrc eslrc lrc8 lrcutf8 lrc1 lrc2 lrcv2 lrcn ttml2 itt dfxp webvtt sbv smi sami mpl2 bcc json3 srv1 srv2 srv3 ytt json xml yaml yml lyrics lyric lyr tlrc rlrc sub lab")
var Extensions = append(slices.Clone(textExtensions), "mid", "midi", "kar")
var charsets = []string{"UTF-8", "UTF-16 LE", "UTF-16 BE", "GB18030", "Big5", "Shift JIS", "EUC-JP", "EUC-KR", "Windows-1252", "Windows-1251"}

func Writable(path string) bool {
	return slices.Contains(textExtensions, strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), "."))
}

func TextExtensions() []string { return slices.Clone(textExtensions) }
func Charsets() []string       { return slices.Clone(charsets) }
func Supported(path string) bool {
	return slices.Contains(Extensions, strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), "."))
}

// Multi-part extensions are deliberately exact. Avoid importing a same-name
// settings .json, unrelated .xml or .yaml as a song lyric.
var sidecarExtensions = strings.Fields("lrc ttml vtt yrc qrc krc srt ass ssa trc lrcx snc txt echo-lyrics.json spl lys lyl lqe ksc awlrc elrc eslrc lrc8 lrcutf8 lrc1 lrc2 lrcv2 lrcn ttml2 itt dfxp webvtt sbv smi sami mpl2 bcc json3 srv1 srv2 srv3 ytt lyrics.json lyrics.xml lyricsfile.yaml lyricsfile.yml lyrics lyric lyr tlrc rlrc ja.lrc zh.lrc en.lrc romaji.lrc trans.lrc sub lab")

// Extension is shared by single-track, detailed and batch exports.
func Extension(kind string) string {
	switch kind {
	case EchoJSON:
		return "echo-lyrics.json"
	case "增强 LRC", "LRC":
		return "lrc"
	case "Lyrics JSON", bundleJSON:
		return "lyrics.json"
	case "Lyrics YAML":
		return "lyricsfile.yml"
	case "MicroDVD":
		return "sub"
	}
	ext := strings.ToLower(kind)
	if slices.Contains(textExtensions, ext) {
		return ext
	}
	return "txt"
}

type Document struct{ Text, Encoding string }

func Open(path, charset string) (Document, error) {
	f, e := os.Open(path)
	if e != nil {
		return Document{}, e
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	if e != nil {
		return Document{}, e
	}
	if len(data) > MaxBytes {
		return Document{}, errors.New("歌词文件超过 4 MiB")
	}
	if Supported(path) && !Writable(path) {
		return importMIDI(data, charset)
	}
	return Decode(data, charset)
}
func Decode(b []byte, charset string) (Document, error) {
	bad := errors.New("无法识别该二进制歌词，请导入文本版歌词")
	if bytes.HasPrefix(b, []byte("krc1")) || bytes.HasPrefix(b, []byte{0x98, 0x25, 0xb0, 0xac}) {
		return Document{}, bad
	}
	if charset == "" || charset == "自动" {
		switch {
		case bytes.HasPrefix(b, []byte{255, 254}):
			charset = "UTF-16 LE"
		case bytes.HasPrefix(b, []byte{254, 255}):
			charset = "UTF-16 BE"
		case looksUTF16(b, 1):
			charset = "UTF-16 LE"
		case looksUTF16(b, 0):
			charset = "UTF-16 BE"
		case utf8.Valid(b):
			charset = "UTF-8"
		default:
			charset = "GB18030"
		}
	}
	var codec encoding.Encoding
	switch charset {
	case "GB18030":
		codec = simplifiedchinese.GB18030
	case "Big5":
		codec = traditionalchinese.Big5
	case "Shift JIS":
		codec = japanese.ShiftJIS
	case "EUC-JP":
		codec = japanese.EUCJP
	case "EUC-KR":
		codec = korean.EUCKR
	case "Windows-1252":
		codec = charmap.Windows1252
	case "Windows-1251":
		codec = charmap.Windows1251
	case "UTF-16 LE":
		codec = unicode.UTF16(unicode.LittleEndian, unicode.UseBOM)
	case "UTF-16 BE":
		codec = unicode.UTF16(unicode.BigEndian, unicode.UseBOM)
	case "UTF-8":
	default:
		return Document{}, errors.New("未知编码")
	}
	if codec != nil {
		decoded, e := codec.NewDecoder().Bytes(b)
		if e != nil || bytes.Contains(decoded, []byte("�")) {
			return Document{}, errors.New("编码无法识别，请手动选择字符集")
		}
		b = decoded
	}
	if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return Document{}, bad
	}
	if len(b) > MaxBytes {
		return Document{}, errors.New("解码后的歌词超过 4 MiB")
	}
	text := strings.TrimPrefix(string(b), "\ufeff")
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	return Document{text, charset}, nil
}
func Export(path, text string) error {
	if !Writable(path) {
		return errors.New("请选择歌词文件扩展名，避免覆盖其他类型文件")
	}
	text = UTF8Text(text)
	if !utf8.ValidString(text) || len(text) > MaxBytes {
		return errors.New("歌词超过 4 MiB 或编码异常")
	}
	tmp, e := os.CreateTemp(filepath.Dir(path), ".meikotag-lyrics-*")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	_, e = io.WriteString(tmp, text)
	if e == nil {
		e = tmp.Sync()
	}
	ce := tmp.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	return os.Rename(tmp.Name(), path)
}
