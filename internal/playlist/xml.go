package playlist

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"strings"
)

var attribute = regexp.MustCompile("([[:alnum:]_.:-]+)\\s*=\\s*(?:\"([^\"]*)\"|'([^']*)')")

// Use the XML parser to identify the element and unescape its values. Its
// offsets allow an edit without reserializing comments, namespaces or tags.
func (r *rewrite) xml(ctx context.Context, ext string) error {
	d := xml.NewDecoder(bytes.NewReader(r.data))
	d.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil } // already decoded
	var stack []string
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		from := int(d.InputOffset())
		token, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return errors.New("歌单 XML 不完整")
		}
		to := int(d.InputOffset())
		raw := r.data[from:to]
		switch t := token.(type) {
		case xml.StartElement:
			tag := strings.ToLower(t.Name.Local)
			if len(stack) > 128 {
				return errors.New("歌单嵌套过深")
			}
			stack = append(stack, tag)
			for _, a := range t.Attr {
				if a.Name.Local == "base" && a.Name.Space == "http://www.w3.org/XML/1998/namespace" {
					return errors.New("含自定义 XML 基址，无法确定歌单路径")
				}
			}
			smil := ext == ".smil" || ext == ".sml"
			if (ext == ".asx" || smil) && tag == "base" {
				return errors.New("含自定义歌单基址，无法确定歌单路径")
			}
			if smil && tag == "meta" {
				for _, a := range t.Attr {
					if strings.EqualFold(a.Name.Local, "name") && strings.EqualFold(a.Value, "base") {
						return errors.New("含自定义 SMIL 基址，无法确定歌单路径")
					}
				}
			}
			key := ""
			switch {
			case (ext == ".wpl" || ext == ".zpl") && tag == "media":
				key = "src"
			case smil && (tag == "audio" || tag == "media" || tag == "ref" || tag == "video"):
				key = "src"
			case ext == ".b4s" && tag == "entry":
				key = "playstring"
			case ext == ".asx" && (tag == "ref" || tag == "entryref"):
				key = "href"
			default:
				continue
			}
			for _, a := range t.Attr {
				if a.Name.Space != "" || !strings.EqualFold(a.Name.Local, key) {
					continue
				}
				value, ok := r.reference(a.Value, playlistPath)
				if !ok {
					continue
				}
				found := false
				for _, m := range attribute.FindAllSubmatchIndex(raw, -1) {
					if !strings.EqualFold(string(raw[m[2]:m[3]]), key) {
						continue
					}
					lo, hi := m[4], m[5]
					if lo < 0 {
						lo, hi = m[6], m[7]
					}
					if err := r.xmlValue(from+lo, from+hi, value); err != nil {
						return err
					}
					found = true
					break
				}
				if !found {
					return errors.New("无法定位歌单路径属性")
				}
			}
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			n := len(stack)
			if ext != ".xspf" || n < 2 || stack[n-1] != "location" || stack[n-2] != "track" {
				continue
			}
			value, ok := r.reference(strings.TrimSpace(string(t)), fileURI)
			if !ok {
				continue
			}
			cdata := bytes.HasPrefix(raw, []byte("<![CDATA["))
			if cdata {
				from += 9
				raw = r.data[from : to-3]
			}
			core := bytes.TrimSpace(raw)
			from += bytes.Index(raw, core)
			if cdata {
				err = r.replace(from, from+len(core), value)
			} else {
				err = r.xmlValue(from, from+len(core), value)
			}
			if err != nil {
				return err
			}
		}
	}
}
func (r *rewrite) xmlValue(start, end int, value string) error {
	var b bytes.Buffer
	if err := xml.EscapeText(&b, []byte(value)); err != nil {
		return err
	}
	return r.replace(start, end, b.String())
}
