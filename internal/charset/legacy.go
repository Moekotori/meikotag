package charset

import (
	"bytes"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/transform"
)

// Only break ties between the primary Big5 and GB rows with frequent
// function characters. Names and titles must not decide the repertoire.
const commonHan = "的一是不了人我你他她它们們和有在这這那来來去都也上说說下时時出要就到可没沒还還对對只" +
	"里裡过過会會从從为為以得着著给給让讓把又能被个個中什么麼与與无無"
const commonHangul = "가각간강같개거건것게겨고과구국군그금기김까께꽃꿈끝나날남내너네녕노누눈는늘니다달대더" +
	"도동들디때떻또라람랑래럼려련로루를름리마막만말매모목무문물미바밤별보복봄부비빛사산살" +
	"상새서선성세소속수스시신싶씨아악안야약어억언없에엔여연영오와왜요우울움원유은을음의이" +
	"인일있자작장저전정제조좀좋줘지직진차처천최친태테트픈하한할함해햇행혀현호혼화회"
const cyrillicPairs = "ст но то на ен ов ни ра во ко ро по пр ос не го ал ли та ор ан ре " +
	"ер от ол ти те ка ет ла де ит ат ил за ле ва ом ве ар тр ив ри ем " +
	"ас ме ин ло ис ог од мо ед пе ие ми ир ты че ый вы ес сн да ое лю " +
	"юб бо ви ус ск ая ки ий ыи ез зд жа зы зи ик ку му уз ык"

// Build once on the first legacy input. Avoid repeatedly scanning the
// frequency lists when a long lyrics file fits several code pages.
var commonRunes = sync.OnceValue(func() map[rune]struct{} {
	set := make(map[rune]struct{}, 300)
	for _, r := range commonHan + commonHangul {
		set[r] = struct{}{}
	}
	return set
})

func guessLegacy(b []byte) Format {
	// A long ASCII header says nothing about the encoding. Start at the
	// first high byte and never transcode an entire document per candidate.
	i := 0
	for i < len(b) && b[i] < 128 {
		i++
	}
	if i == len(b) {
		return Format{Name: "UTF-8"}
	}
	const sample = 4096
	end := min(len(b), i+sample)
	src := b[max(0, i-1):end]
	scratch := make([]byte, 3*len(src)+8)
	result := Format{Name: "GB18030"}
	best, second := -1<<30, -1<<30
	for _, name := range [...]string{"GB18030", "Big5", "Shift JIS", "EUC-JP", "EUC-KR", "Windows-1251", "KOI8-R", "CP866", "Windows-1252"} {
		d := Codec(name).NewDecoder()
		n, _, err := d.Transform(scratch, src, end == len(b))
		if (err != nil && !(end < len(b) && err == transform.ErrShortSrc)) || bytes.Contains(scratch[:n], []byte("\ufffd")) {
			continue
		}
		score := plausibility(scratch[:n], name) + primaryRanges(src, name)
		if score > best {
			result.Alternative, second = result.Name, best
			result.Name, best = name, score
		} else if score > second {
			result.Alternative, second = name, score
		}
	}
	// Only offer another reading for short, closely scored legacy inputs.
	// A partial sample cannot establish a second valid encoding.
	if len(b) > sample || second < 0 || best-second > 2 {
		result.Alternative = ""
	}
	return result
}

// Prefer the frequently used rows of each multibyte repertoire to rare
// extension characters. Shift JIS Level 1 often overlaps GBK extensions,
// and ordinary Big5 ideographs overlap EUC-JP's kana rows.
func primaryRanges(b []byte, name string) int {
	if name != "GB18030" && name != "Shift JIS" && name != "Big5" && name != "EUC-KR" {
		return 0
	}
	score := 0
	for len(b) >= 2 {
		lead, trail := b[0], b[1]
		b = b[1:]
		if lead < 128 || name == "Shift JIS" && lead >= 0xa1 && lead <= 0xdf {
			continue
		}
		b = b[1:]
		switch name {
		case "Shift JIS":
			code := uint16(lead)<<8 | uint16(trail)
			if code >= 0x889f && code <= 0x9872 {
				score += 7
			}
		case "GB18030":
			if lead >= 0xb0 && lead <= 0xd7 && trail >= 0xa1 {
				score += 6
			}
			if trail >= '0' && trail <= '9' && len(b) >= 2 {
				score += 12
				b = b[2:]
			}
		case "Big5":
			if lead >= 0xa4 && lead <= 0xc6 {
				score += 6
			}
		case "EUC-KR":
			if lead >= 0xb0 && lead <= 0xc8 && trail >= 0xa1 {
				score++
			}
		}
	}
	return score
}

func plausibility(text []byte, name string) int {
	common := commonRunes()
	score := 0
	var prev rune
	var run, kana int
	var pair [4]byte
	for len(text) > 0 {
		r, n := utf8.DecodeRune(text)
		text = text[n:]
		if r >= 0x3041 && r <= 0x30ff {
			kana++
		} else {
			kana = 0
		}
		cyrillic := r >= 'А' && r <= 'я' || r == 'ё' || r == 'Ё'
		if !cyrillic {
			run = 0
		}
		switch {
		case r < 128:
		case r >= 0x4e00 && r <= 0x9fff:
			score += 2
			if _, ok := common[r]; ok && (name == "Big5" || name == "GB18030") {
				score++
			}
			if name == "EUC-KR" {
				score -= 3
			}
		case kana > 0:
			if name == "Shift JIS" || name == "EUC-JP" {
				// A pair of kana can be ordinary Big5. Longer runs are
				// stronger evidence, even when the input also has kanji.
				score += 7
				if kana >= 3 {
					score += 14
				}
			} else {
				score += 2
			}
		case r >= 0xac00 && r <= 0xd7a3:
			// Several uncommon syllables in a row often come from the same
			// byte range as ordinary GB2312 text. Require language evidence.
			if _, ok := common[r]; ok {
				score += 10
			} else {
				score--
			}
		case r > 0xffff:
			if name == "GB18030" {
				score += 10
			} else {
				score -= 3
			}
		case cyrillic:
			if name == "Windows-1251" || name == "KOI8-R" || name == "CP866" {
				if r >= 'А' && r <= 'Я' {
					if run > 0 {
						score -= 4
					}
					r += 'а' - 'А'
				}
				if run > 0 {
					score += 2
					utf8.EncodeRune(pair[:], prev)
					utf8.EncodeRune(pair[2:], r)
					if strings.Contains(cyrillicPairs, string(pair[:])) {
						score += 5
					}
				} else {
					score--
				}
				run++
			}
		case r >= 0xff61 && r <= 0xff9f:
			score--
		case r >= 0x3000 && r <= 0x303f || r >= 0xff01 && r <= 0xff60:
			score += 3
		case name == "Windows-1252" && !unicode.Is(unicode.Cf, r):
			if prev >= 128 || len(text) > 0 && text[0] >= 128 {
				score -= 4
			} else {
				score += 5
			}
		default:
			score -= 4
		}
		prev = r
	}
	return score
}
