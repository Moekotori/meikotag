// Package lyrics treats the source as the master copy. Parsing a preview
// never replaces the original text or removes unrecognized timing/markup.
package lyrics

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"meikotag/internal/boundedfile"
)

const MaxBytes = 4 << 20

var textExtensions = strings.Fields("lrc txt ttml elrc yrc qrc krc srt vtt ass ssa trc lrcx snc spl lys lyl lqe ksc awlrc eslrc lrc8 lrcutf8 lrc1 lrc2 lrcv2 lrcn ttml2 itt dfxp webvtt sbv smi sami mpl2 bcc json3 srv1 srv2 srv3 ytt json xml yaml yml lyrics lyric lyr tlrc rlrc sub lab")
var midiExtensions = strings.Fields("mid midi kar rmi rmid smf")
var Extensions = inputExtensions()

func Writable(path string) bool {
	return slices.Contains(textExtensions, strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), "."))
}

func TextExtensions() []string { return slices.Clone(textExtensions) }
func Supported(path string) bool {
	_, _, ok := inputType(path)
	return ok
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
	data, e := boundedfile.Read(context.Background(), path, MaxBytes)
	if errors.Is(e, boundedfile.ErrTooLarge) {
		return Document{}, errors.New("歌词文件超过 4 MiB")
	}
	if e != nil {
		return Document{}, e
	}
	name, compression, supported := inputType(path)
	if compression != "" {
		if !supported {
			return Document{}, errCompressed
		}
		data, e = unpackLyrics(data, compression, name)
		if e != nil {
			return Document{}, e
		}
	}
	if supported && !Writable(name) {
		return importMIDI(data, charset)
	}
	return Decode(data, charset)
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
