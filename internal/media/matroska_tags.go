package media

import (
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	mkTag     = 0x7373
	mkTargets = 0x63c0
	mkSimple  = 0x67c8
	mkName    = 0x45a3
	mkString  = 0x4487
)

var mkNames = map[string]string{
	"TRACKNUMBER": "PART_NUMBER", "ALBUMARTIST": "ALBUM_ARTIST",
	"TRACKTOTAL": "TOTAL_PARTS", "DISCNUMBER": "DISC", "DATE": "DATE_RELEASED",
	"LABEL": "PUBLISHER", "ENCODEDBY": "ENCODED_BY",
}

func mkKey(name string) string {
	name = strings.ToUpper(name)
	for key, disk := range mkNames {
		if disk == name {
			return key
		}
	}
	if name == "TRACK" {
		return "TRACKNUMBER"
	}
	return logicalName(name)
}

type mkField struct {
	key, value string
	items      []ebItem
}

// Only expose flat, unambiguous strings to the field editor. In particular,
// preserve chapter tags, localized names, nested credits and stream stats.
func (m *mkIndex) fields(tag ebItem) ([]ebItem, map[int]mkField, error) {
	if tag.id != mkTag {
		return nil, nil, nil
	}
	fields, err := ebItems(tag.data)
	if err != nil {
		return nil, nil, err
	}
	stream := false
	for _, v := range fields {
		if v.id != mkTargets {
			continue
		}
		targets, e := ebItems(v.data)
		if e != nil {
			return nil, nil, e
		}
		for _, t := range targets {
			switch t.id {
			case 0x63c5:
				if uid := ebNum(t.data); uid != m.uid && uid != 0 {
					return fields, nil, nil
				}
				stream = true
			case 0x68ca:
				if n := ebNum(t.data); n != 30 && n != 50 {
					return fields, nil, nil
				}
			case 0x63ca, 0xec, 0xbf:
			default:
				return fields, nil, nil
			}
		}
	}
	out := map[int]mkField{}
	for i, v := range fields {
		if v.id != mkSimple {
			continue
		}
		items, e := ebItems(v.data)
		if e != nil {
			return nil, nil, e
		}
		name, val := ebText(ebValue(items, mkName)), ebValue(items, mkString)
		if name == "" || len(name) > 256 || val == nil || !utf8.ValidString(name) || !utf8.Valid(val) {
			continue
		}
		key := mkKey(name)
		if stream && (key == "ENCODER" || key == "DURATION" || key == "BPS" || strings.HasPrefix(key, "NUMBER_OF_") || strings.HasPrefix(key, "_STATISTICS_")) {
			continue
		}
		editable := true
		for _, it := range items {
			switch it.id {
			case mkName, mkString, 0xec, 0xbf:
			case 0x447a, 0x447b:
				if lang := ebText(it.data); lang != "" && lang != "und" {
					editable = false
				}
			case 0x4484:
				if ebNum(it.data) == 0 {
					editable = false
				}
			default:
				editable = false
			}
		}
		if editable {
			out[i] = mkField{key, ebText(val), items}
		}
	}
	return fields, out, nil
}

func (m *mkIndex) readTags(r *Record, full bool) error {
	for _, tag := range m.tags {
		raw, fields, err := m.fields(tag)
		if err != nil {
			return err
		}
		for i := range raw {
			v, ok := fields[i]
			if !ok || v.value == "" {
				continue
			}
			if IsLyrics(v.key) {
				r.HasLyrics = true
			}
			if full || v.key == "TITLE" || v.key == "ARTIST" || v.key == "ALBUM" {
				r.Tags[v.key] = append(r.Tags[v.key], v.value)
			}
		}
	}
	return nil
}

func mkNewField(k, v string) []byte {
	name := mkNames[k]
	if name == "" {
		name = diskName(k)
	}
	data := ebEncode(mkName, []byte(name))
	data = append(data, ebEncode(mkString, []byte(v))...)
	return ebEncode(mkSimple, data)
}

func (m *mkIndex) tagData(changes Tags) ([]byte, error) {
	edited := map[string]bool{}
	var out []byte
	for _, tag := range m.tags {
		if tag.id == 0xbf {
			continue
		}
		items, fields, err := m.fields(tag)
		if err != nil {
			return nil, err
		}
		modified, hasFields := false, false
		var content []byte
		for i, item := range items {
			if item.id == 0xbf {
				continue
			}
			v, ok := fields[i]
			replacement, change := changes[v.key]
			if !ok || !change {
				content = append(content, item.raw...)
				hasFields = hasFields || item.id != mkTargets && item.id != 0xec
				continue
			}
			modified = true
			if edited[v.key] {
				continue
			}
			edited[v.key] = true
			for j, value := range replacement {
				if j > 0 {
					// Duplicate the value, never the source's potentially large
					// Void/padding elements for every additional artist.
					content = append(content, mkNewField(v.key, value)...)
					continue
				}
				var simple []byte
				for _, el := range v.items {
					switch el.id {
					case 0xbf, 0xec:
					case mkString:
						simple = append(simple, ebEncode(mkString, []byte(value))...)
					default:
						simple = append(simple, el.raw...)
					}
				}
				content = append(content, ebEncode(mkSimple, ebCRC(v.items, simple))...)
				hasFields = true
			}
		}
		if !modified {
			out = append(out, tag.raw...)
		} else if hasFields {
			out = append(out, ebEncode(mkTag, ebCRC(items, content))...)
		}
	}
	var added []byte
	for _, k := range slices.Sorted(maps.Keys(changes)) {
		if edited[k] {
			continue
		}
		for _, v := range changes[k] {
			added = append(added, mkNewField(k, v)...)
		}
	}
	if len(added) != 0 {
		data := append(ebEncode(mkTargets, nil), added...)
		out = append(out, ebEncode(mkTag, data)...)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return ebCRC(m.tags, out), nil
}
