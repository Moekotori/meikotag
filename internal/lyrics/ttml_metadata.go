package lyrics

import (
	"encoding/xml"
	"errors"
	"strings"
)

// iTunes metadata can link alternate text to a paragraph by itunes:key
// instead of putting a role span in the paragraph. Keep the inline version
// if both are present. The sheet has one translation lane, so prefer the
// first Chinese translation and otherwise keep the first one encountered.
type ttmlAlternative struct {
	translation, roman, kana string
	chinese                  bool
}
type ttmlAlternatives map[string]ttmlAlternative

func (a ttmlAlternatives) read(d *xml.Decoder, start xml.StartElement) error {
	lang := strings.ToLower(xmlValue(start, "lang"))
	translation := start.Name.Local == "translation"
	chinese := lang == "zh" || strings.HasPrefix(lang, "zh-")
	kana := strings.Contains(lang, "-hira") || strings.Contains(lang, "-kana") || strings.Contains(lang, "-jpan")
	var id string
	var text strings.Builder
	depth := 1
	for depth > 0 {
		tok, e := d.Token()
		if e != nil {
			return e
		}
		switch el := tok.(type) {
		case xml.StartElement:
			depth++
			if depth > 128 {
				return errors.New("TTML 元数据嵌套过深")
			}
			switch el.Name.Local {
			case "text":
				id = strings.TrimPrefix(xmlValue(el, "for"), "#")
				text.Reset()
			case "br":
				if id != "" {
					text.WriteByte('\n')
				}
			}
		case xml.CharData:
			if id != "" {
				s := string(el)
				if !strings.Contains(s, "\n") || strings.TrimSpace(s) != "" {
					text.WriteString(s)
				}
			}
		case xml.EndElement:
			depth--
			if el.Name.Local != "text" || id == "" {
				continue
			}
			v := strings.TrimSpace(text.String())
			if v != "" {
				t := a[id]
				switch {
				case translation:
					if t.translation == "" || chinese && !t.chinese {
						t.translation, t.chinese = v, chinese
					}
				case kana:
					if t.kana == "" {
						t.kana = v
					}
				case t.roman == "":
					t.roman = v
				}
				a[id] = t
			}
			id = ""
		}
	}
	return nil
}
func (v ttmlAlternative) apply(c *Cue) {
	if c.Translation == "" {
		c.Translation = v.translation
	}
	if c.Roman == "" {
		c.Roman = v.roman
	}
	if c.Kana == "" {
		c.Kana = v.kana
	}
}
