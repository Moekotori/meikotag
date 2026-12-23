package echo

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"meikotag/internal/charset"
	"meikotag/internal/media"
)

// A table is exchanged through ECHO's official UI. Manual playback gain is
// local catalog state, and is deliberately omitted from the audio tag patch.
const MaxRows = 200
const TableLimit = 1024 * 1024

var tableFields = [][2]string{
	{"title", "TITLE"}, {"artist", "ARTIST"}, {"album", "ALBUM"}, {"albumArtist", "ALBUMARTIST"},
	{"trackNumber", "TRACKNUMBER"}, {"totalTracks", "TRACKTOTAL"}, {"discNumber", "DISCNUMBER"}, {"totalDiscs", "DISCTOTAL"},
	{"date", "DATE"}, {"genre", "GENRE"}, {"composer", "COMPOSER"}, {"bpm", "BPM"}, {"comment", "COMMENT"},
	{"lyricist", "LYRICIST"}, {"label", "LABEL"}, {"isrc", "ISRC"}, {"copyright", "COPYRIGHT"}, {"releaseDate", "RELEASEDATE"},
	{"titleSort", "TITLESORT"}, {"artistSort", "ARTISTSORT"}, {"albumSort", "ALBUMSORT"}, {"lyrics", "LYRICS"},
}

type TableRow struct {
	ID, Filename string
	Tags         media.Tags
}

func multi(key string) bool { return key == "ARTIST" || key == "ALBUMARTIST" || key == "GENRE" }
func tableKey(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	switch n {
	case "trackid", "filename", "echotagformat":
		return n
	case "track", "trackno":
		return "TRACKNUMBER"
	case "disc", "discno":
		return "DISCNUMBER"
	case "tracktotal":
		return "TRACKTOTAL"
	case "disctotal":
		return "DISCTOTAL"
	case "year":
		return "DATE"
	case "publisher":
		return "LABEL"
	}
	for _, f := range tableFields {
		if strings.EqualFold(n, f[0]) {
			return f[1]
		}
	}
	return ""
}
func checkCell(k string, vs []string) error {
	if len(vs) == 0 {
		return nil
	}
	if len(vs) > 32 || !multi(k) && len(vs) > 1 {
		return fmt.Errorf("%s 的值数量超过 ECHO 上限", k)
	}
	for _, v := range vs {
		if v == "" || strings.ContainsRune(v, 0) || !utf8.ValidString(v) || k != "LYRICS" && len(v) > 131072 {
			return fmt.Errorf("%s 包含空值、无效字符或字段过长", k)
		}
	}
	v := vs[0]
	switch k {
	case "TRACKNUMBER", "DISCNUMBER", "TRACKTOTAL", "DISCTOTAL":
		n, e := strconv.ParseUint(v, 10, 32)
		if e != nil || n == 0 {
			return fmt.Errorf("%s 需要正整数", k)
		}
	case "BPM":
		n, e := strconv.ParseFloat(v, 64)
		if e != nil || !(n > 0 && n < 1000) {
			return errors.New("BPM 应在 0 到 1000 之间")
		}
	case "DATE", "RELEASEDATE":
		for _, layout := range []string{"2006", "2006-01", "2006-01-02"} {
			if _, e := time.Parse(layout, v); e == nil {
				return nil
			}
		}
		return fmt.Errorf("%s 需要 YYYY、YYYY-MM 或 YYYY-MM-DD 格式", k)
	}
	return nil
}
func splitIndexes(t media.Tags) error {
	for _, key := range []string{"TRACK", "DISC"} {
		k, total := key+"NUMBER", key+"TOTAL"
		if n, rest, ok := strings.Cut(t.First(k), "/"); ok {
			if len(t[k]) > 1 {
				return fmt.Errorf("%s 有多个值", k)
			}
			if v := t.First(total); v != "" && v != rest {
				return fmt.Errorf("%s 的总数冲突", k)
			}
			t[k] = []string{n}
			t[total] = []string{rest}
		}
		n1, _ := strconv.Atoi(t.First(k))
		n2, _ := strconv.Atoi(t.First(total))
		if n2 != 0 && n2 < n1 {
			return fmt.Errorf("%s 大于总数", k)
		}
	}
	return nil
}

// TableWriter enforces both ECHO limits using the actual UTF-8 TSV bytes,
// including quoting and the header. Emit consumes the bytes synchronously.
type TableWriter struct {
	Lyrics      bool
	Emit        func([]byte) error
	sheet, line bytes.Buffer
	csv         *csv.Writer
	header      []byte
	count       int
}

func (p *TableWriter) Append(row TableRow) error {
	fields := tableFields
	if !p.Lyrics {
		fields = fields[:len(fields)-1]
	}
	if p.csv == nil {
		p.csv = csv.NewWriter(&p.line)
		p.csv.Comma = '\t'
		header := []string{"trackId", "filename", "echoTagFormat"}
		for _, f := range fields {
			header = append(header, f[0])
		}
		if err := p.csv.Write(header); err != nil {
			return err
		}
		p.csv.Flush()
		if err := p.csv.Error(); err != nil {
			return err
		}
		p.header = bytes.Clone(p.line.Bytes())
	}
	if row.ID == "" && row.Filename == "" {
		return errors.New("缺少 ECHO ID 或文件名")
	}
	values := []string{row.ID, row.Filename, "2"}
	tags := row.Tags.Copy()
	if err := splitIndexes(tags); err != nil {
		return fmt.Errorf("%s · %w", row.Filename, err)
	}
	for _, f := range fields {
		k := f[1]
		if err := checkCell(k, tags[k]); err != nil {
			return fmt.Errorf("%s · %w", row.Filename, err)
		}
		v := tags.First(k)
		if multi(k) {
			v = Join(tags[k])
		}
		values = append(values, v)
	}
	p.line.Reset()
	if err := p.csv.Write(values); err != nil {
		return err
	}
	p.csv.Flush()
	if err := p.csv.Error(); err != nil {
		return err
	}
	if len(p.header)+p.line.Len() > TableLimit {
		return fmt.Errorf("%s 单行已超过 ECHO 的 1 MiB 限制，请单独导出歌词", row.Filename)
	}
	if p.count == MaxRows || p.sheet.Len()+p.line.Len() > TableLimit {
		if err := p.Flush(); err != nil {
			return err
		}
	}
	if p.count == 0 {
		p.sheet.Write(p.header)
	}
	p.sheet.Write(p.line.Bytes())
	p.count++
	return nil
}
func (p *TableWriter) Flush() error {
	if p.count == 0 {
		return nil
	}
	if err := p.Emit(p.sheet.Bytes()); err != nil {
		return err
	}
	p.sheet.Reset()
	p.count = 0
	return nil
}
func EncodeTable(rows []TableRow, lyrics bool) ([]byte, error) {
	if len(rows) == 0 || len(rows) > MaxRows {
		return nil, errors.New("每份 ECHO 表格需要 1 到 200 首曲目")
	}
	p := TableWriter{Lyrics: lyrics, Emit: func([]byte) error {
		return errors.New("表格超过 ECHO 的 1 MiB 限制，请减少曲目或不含歌词导出")
	}}
	for _, row := range rows {
		if err := p.Append(row); err != nil {
			return nil, err
		}
	}
	return p.sheet.Bytes(), nil
}

func ReadTable(path string) ([]TableRow, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, TableLimit+1))
	if e != nil {
		return nil, e
	}
	return DecodeTable(b)
}
func DecodeTable(b []byte) ([]TableRow, error) {
	b, _, err := charset.Decode(b, "", TableLimit)
	if err != nil {
		return nil, fmt.Errorf("ECHO 表格无法读取，原文件和解码后均须在 1 MiB 以内 · %w", err)
	}
	first, _, _ := bytes.Cut(b, []byte("\n"))
	r := csv.NewReader(bytes.NewReader(b))
	if bytes.IndexByte(first, '\t') >= 0 {
		r.Comma = '\t'
	}
	head, err := r.Read()
	if err != nil {
		return nil, err
	}
	if len(head) > 64 {
		return nil, errors.New("表格列数超过 64")
	}
	seen := map[string]bool{}
	known := 0
	for i, k := range head {
		name := tableKey(k)
		head[i] = name
		if name == "" {
			continue
		}
		if seen[name] {
			return nil, fmt.Errorf("重复的列 %s", k)
		}
		seen[name] = true
		if name == strings.ToUpper(name) {
			known++
		}
	}
	if !seen["trackid"] && !seen["filename"] || known == 0 {
		return nil, errors.New("表格需包含 trackId 或 filename，以及至少一项音频标签")
	}
	rows := []TableRow{}
	for {
		cols, e := r.Read()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, e
		}
		if len(rows) == MaxRows {
			return nil, errors.New("单次导入最多 200 行")
		}
		row := TableRow{Tags: media.Tags{}}
		for i, s := range cols {
			k := head[i]
			switch k {
			case "trackid":
				row.ID = strings.TrimSpace(s)
			case "filename":
				row.Filename = s
			case "echotagformat":
				if strings.TrimSpace(s) != "2" {
					return nil, errors.New("不支持此 echoTagFormat 版本")
				}
			case "":
			default:
				if strings.TrimSpace(s) == "" {
					continue
				}
				if !seen["echotagformat"] {
					s = strings.TrimSpace(s)
				}
				list := []string{s}
				if multi(k) {
					if seen["echotagformat"] {
						list = Split(s)
					} else {
						list = strings.Split(s, "；")
						for j := range list {
							list[j] = strings.TrimSpace(list[j])
						}
						list = slices.DeleteFunc(list, func(v string) bool { return v == "" })
					}
				}
				row.Tags[k] = list
			}
		}
		if row.ID == "" && row.Filename == "" {
			return nil, fmt.Errorf("第 %d 行缺少曲目标识", len(rows)+2)
		}
		if row.Filename != "" && filepath.Base(row.Filename) != row.Filename {
			return nil, errors.New("filename 必须是纯文件名")
		}
		if err := splitIndexes(row.Tags); err != nil {
			return nil, err
		}
		for k, v := range row.Tags {
			if err := checkCell(k, v); err != nil {
				return nil, err
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// Patch preserves the original combined track/disc representation for ID3.
func (row TableRow) Patch(r media.Record) media.Patch {
	tags := row.Tags.Copy()
	for _, k := range []string{"TRACK", "DISC"} {
		n, total := k+"NUMBER", k+"TOTAL"
		before, oldTotal, combined := strings.Cut(r.Tags.First(n), "/")
		if len(tags[n]) == 0 && len(tags[total]) == 0 {
			continue
		}
		if !combined && !r.SupportsSYLT() {
			continue
		}
		if s := tags.First(n); s != "" {
			before = s
		}
		if s := tags.First(total); s != "" {
			oldTotal = s
		}
		if before != "" && oldTotal != "" {
			tags[n] = []string{before + "/" + oldTotal}
			delete(tags, total)
		}
	}
	if first := tags.First("LYRICS"); first != "" {
		tags["LYRICS"] = media.KeepOtherLyrics(r.Tags["LYRICS"], first)
	}
	for k, v := range tags {
		if slices.Equal(r.Tags[k], v) {
			delete(tags, k)
		}
	}
	return media.Patch{Tags: tags}
}
