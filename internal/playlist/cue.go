package playlist

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
)

// CUE describes track boundaries inside a file. Change only a complete FILE
// operand, never TRACK, INDEX, TITLE, CDTEXTFILE or a path in a REM comment.
func (r *rewrite) cue(ctx context.Context) error {
	const space = " \t"
	for pos := 0; pos < len(r.data); {
		if err := ctx.Err(); err != nil {
			return err
		}
		line := r.data[pos:]
		if i := bytes.IndexAny(line, "\r\n"); i >= 0 {
			line = line[:i]
		}
		start := pos
		pos += len(line) + 1
		trim := bytes.TrimLeft(line, space)
		if len(trim) < 4 || !bytes.EqualFold(trim[:4], []byte("FILE")) || len(trim) > 4 && trim[4] != ' ' && trim[4] != '\t' {
			continue
		}
		arg := bytes.TrimLeft(trim[4:], space)
		at := start + len(line) - len(arg)
		quoted := len(arg) > 0 && arg[0] == '"'
		sep := bytes.IndexAny(arg, space)
		if quoted {
			sep = bytes.IndexByte(arg[1:], '"') + 1
			if sep == 0 || sep+1 >= len(arg) || arg[sep+1] != ' ' && arg[sep+1] != '\t' {
				return errors.New("CUE 的 FILE 路径引号不完整")
			}
			sep++
		}
		if sep <= 0 || len(bytes.Fields(arg[sep:])) != 1 {
			return errors.New("无法核对 CUE 的 FILE 语句")
		}
		ref := arg[:sep]
		if quoted {
			ref = ref[1 : len(ref)-1]
		}
		value, ok := r.reference(string(ref), cuePath)
		if !ok {
			continue
		}
		if strings.ContainsAny(value, "\"\r\n\x00") {
			return errors.New("CUE 无法表示新路径")
		}
		// A new edition may change the container, invalidating the FILE
		// type and the track boundaries. Do not silently repoint the cue.
		if !strings.EqualFold(filepath.Ext(string(ref)), filepath.Ext(value)) {
			return errors.New("CUE 的音频格式已变化，请先核对文件类型和分轨时间")
		}
		if quoted || strings.ContainsAny(value, space) {
			value = "\"" + value + "\""
		}
		if err := r.replace(at, at+sep, value); err != nil {
			return err
		}
	}
	return nil
}
