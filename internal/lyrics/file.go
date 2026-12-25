// Package lyrics treats the source as the master copy. Parsing a preview
// never replaces the original text or removes unrecognized timing/markup.
package lyrics

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"meikotag/internal/boundedfile"
)

const MaxBytes = 4 << 20

var textExtensions = strings.Fields("lrc txt ttml elrc yrc qrc krc srt vtt ass ssa trc lrcx snc spl lys lyl lqe ksc awlrc eslrc lrc8 lrcutf8 lrc1 lrc2 lrcv2 lrcn ttml2 itt dfxp webvtt sbv smi sami mpl2 bcc json3 srv1 srv2 srv3 ytt json xml yaml yml lyrics lyric lyr tlrc rlrc sub lab")
var midiExtensions = strings.Fields("mid midi kar rmi rmid smf")
var Extensions = inputExtensions()

var textExtension = func() map[string]bool {
	m := make(map[string]bool, len(textExtensions))
	for _, ext := range textExtensions {
		m[ext] = true
	}
	return m
}()

func extension(path string) string {
	return strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
}

func Writable(path string) bool { return textExtension[extension(path)] }

func TextExtensions() []string { return slices.Clone(textExtensions) }
func Supported(path string) bool {
	_, _, ok := inputType(path)
	return ok
}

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
	if textExtension[ext] {
		return ext
	}
	return "txt"
}

type Document struct {
	Text, Encoding string
	Alternative    *Document
}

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
