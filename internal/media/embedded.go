package media

import (
	"errors"
	"os"
	"strings"
)

// The patch is atomic. A container that cannot represent even one of the
// requested fields keeps the whole edit together in the existing companion
// format. A parsing, I/O or verification error must never trigger fallback.
var errCompanion = errors.New("文件内标签无法完整表示这次修改")

type embeddedEditor struct {
	fields  string
	changes func(*os.File, Record, Patch) ([]splice, error)
}

var embeddedEditors = func() map[string]embeddedEditor {
	out := make(map[string]embeddedEditor)
	register := func(formats, keys string, edit func(*os.File, Record, Patch) ([]splice, error)) {
		for name := range strings.FieldsSeq(formats) {
			out[name] = embeddedEditor{keys, edit}
		}
	}
	register("OFR OFS RKA RK", "APEv2", apeChanges)
	register("OMA AA3 OMG", "ID3", omaChanges)
	register("BONK", "ID3", bonkChanges)
	register("LA", "RIFF+ID3", laChanges)
	register("AT3 AT3P AT9 ATRAC ATRAC3 XMA XMA2", "RIFF+ID3", portableChanges)
	register("QCP XWMA", "TITLE ARTIST ALBUM GENRE DATE COMMENT COPYRIGHT TRACKNUMBER", portableChanges)
	register("AU SND", "TITLE ARTIST ALBUM GENRE DATE COMMENT COPYRIGHT TRACKNUMBER LYRICS", auChanges)
	register("SOX", "COMMENT", soxChanges)
	register("IRCAM SF SNDF", "COMMENT", ircamChanges)
	register("VOC", "COMMENT", vocChanges)
	register("DTSHD DTSMA DTSHR", "COMMENT", dtsInfoChanges)
	register("MMF SMAF", "TITLE ARTIST LYRICIST COMPOSER ARRANGER COPYRIGHT", smafChanges)
	register("NIST SPH SPHERE", "TITLE ARTIST", sphereChanges)
	register("SDX", "TITLE", sdxChanges)
	register("8SVX 16SV IFF", "TITLE ARTIST COMMENT COPYRIGHT", voiceChanges)
	register("VQF", "TITLE ARTIST ALBUM COMMENT COPYRIGHT", voiceChanges)
	register("RA RM", "TITLE ARTIST COPYRIGHT COMMENT", realChanges)
	register("NSFE", "TITLE ARTIST COPYRIGHT ENCODEDBY", nsfeChanges)
	register("VGM VGZ", "TITLE TITLE:ORIGINAL ALBUM ALBUM:ORIGINAL GAME_SYSTEM GAME_SYSTEM:ORIGINAL ARTIST ARTIST:ORIGINAL DATE ENCODEDBY COMMENT", vgmChanges)
	register("SAP", "TITLE ARTIST DATE", sapChanges)
	for name := range psfVersions {
		out[name] = embeddedEditor{"TITLE ARTIST ALBUM DATE COMPOSER COPYRIGHT GENRE COMMENT TRACKNUMBER ENCODEDBY", psfChanges}
	}
	for name, fields := range fixedTagSlots {
		keys := make([]string, len(fields))
		for i, slot := range fields {
			keys[i] = slot.key
		}
		out[name] = embeddedEditor{strings.Join(keys, " "), fixedChanges}
	}
	register("SPC", "TITLE ALBUM ARTIST COMMENT", fixedChanges)
	register("AMF DTM DBM FSB", "TITLE", fixedChanges)
	register("PSM", "TITLE", psmChanges)
	register("HCA", "COMMENT", hcaChanges)
	register("KSS", "TITLE", kssChanges)
	register("IT", "TITLE COMMENT", itChanges)
	register("MED MMD0 MMD1 MMD2 MMD3", "TITLE", medChanges)
	register("AY", "ARTIST COMMENT", ayChanges)
	return out
}()

// EmbeddedFields describes the container, even if an earlier edit already
// uses a companion. The latter takes precedence so no existing edits vanish.
func (r Record) EmbeddedFields() string {
	if r.noEmbedded || (r.Format == "FSB" || r.Format == "KSS") && r.Tags.First("TRACKTOTAL") != "1" {
		return ""
	}
	return embeddedEditors[r.Format].fields
}

func (r Record) HasCompanion() bool { return r.companion }

func (r Record) ExternalTags() bool {
	if r.Format == RawDSD || r.Format == SACD || r.companion {
		return true
	}
	return extraFormats[r.Format] != nil && r.EmbeddedFields() == ""
}

// UsesCompanion is also used to explain the intended destination in the UI.
// The writer checks the actual layout and available space on the open file.
func (r Record) UsesCompanion(p Patch) bool {
	if r.ExternalTags() {
		return true
	}
	if extraFormats[r.Format] == nil {
		return false
	}
	fields := r.EmbeddedFields()
	switch fields {
	case "ID3", "RIFF+ID3", "APEv2":
		return false
	}
	if p.ChangeCover {
		return true
	}
	allowed := " " + fields + " "
	slots := fixedTagSlots[r.Format]
	singleLine := r.SoundProgram() || r.Format == "AU" || r.Format == "SND" || r.Format == "SAP"
	for k, values := range p.Tags {
		v := p.Tags.First(k)
		if len(values) > 1 || strings.TrimSpace(v) != v || strings.ContainsAny(k, " \t") || !strings.Contains(allowed, " "+k+" ") {
			return true
		}
		if singleLine && strings.ContainsAny(v, "\r\n") || r.Format == "SAP" && (len(v) > 127 || strings.ContainsRune(v, '"')) {
			return true
		}
		for _, slot := range slots {
			if slot.key == k && (len(v) > slot.size || strings.ContainsAny(v, "\r\n")) {
				return true
			}
		}
	}
	return false
}

func extraChanges(f *os.File, old Record, p Patch) ([]splice, error) {
	spec, ok := embeddedEditors[old.Format]
	if !ok || old.discID == "" || old.companion {
		return nil, errLayout
	}
	return spec.changes(f, old, p)
}

func changedValue(p Patch, key string) (string, bool) {
	values, ok := p.Tags[key]
	if !ok || len(values) == 0 {
		return "", ok
	}
	return values[0], true
}
