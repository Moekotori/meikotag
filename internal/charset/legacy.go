package charset

import (
	"bytes"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/text/transform"
)

// These are tie-breakers for overlapping double-byte ranges, not a dictionary
// or a conversion between scripts. Uncommon characters are still preserved.
const commonHan = "的一是不了人我你妳他她它们們和有在这這那来來去都也上说說下时時出要就到可没沒还還对對只好知里裡很想看过過会會最从從为為以得着著给給让讓把再像又能被多是个個中作大地天小开開何新生谁誰曾如果听聽该該与與无無此什么麼真太长長前后後当當别別走每但才所见見等点點年次已于於些吧边邊将將发發" +
	"情爱愛心思念梦夢回声聲夜空风風雨花海月星光春夏秋冬雪山水云雲阳陽日世界明今昨未来來远遠路方家故事泪淚温溫柔相守笑眼手美丽麗红紅白黑蓝藍色绿綠飞飛落深歌詞词曲音乐樂楽演唱原版翻译譯专輯辑專名标题標題艺藝術术家旧舊测測试試简簡体體繁中文国语國語日韓韩粤粵台臺湾灣龙龍岛島东東京駅恋戀君僕私気朝彼女命本" +
	"王李张張刘劉陈陳杨楊黄黃赵趙吴吳周徐孙孫马馬朱胡郭何高林罗羅郑鄭梁谢謝宋唐许許韩韓冯馮邓鄧曹彭萧蕭田董袁潘于蒋蔣余杜叶葉程苏蘇魏吕呂丁沈任姚卢盧钟鍾江陈国國文华華小子美明永志建平正清真安信新美金英俊中一二三四五六七八九十"
const commonHangul = "가각간강개거건것게겨고구국군그기김나남너네노눈누는니다대더도동들라로루리마만말모무문미바보부사산상새서선성세소수스시신아안어여연영오우원유은을음의이인일자장전정저제조지진차처천최태하한해할행혀현호화회사랑해요녕상악래국어제목테스트다시밤하늘꿈봄꽃빛별달람간금오늘언제까지없있좋아보고싶친구행복음마같와내나너우리에서" +
	"내네니저제그이것저기여기누구어디언제왜어떻게더좀또다시정말아직매일시작처음끝마지막어제오늘내일하루날때날씨비바람겨울가을여름봄햇살거리기억눈물미련약속혼자아픈마음그리움기다려너무보고싶어함께지금까지처럼에서한테에게과와도만엔을를가의로야해줘요"
const cyrillicPairs = "ст но то на ен ов ни ра во ко ро по пр ос не го ал ли та ор ан ре ер от ол ти те ка ет ла де ит ат ил за ле ва ом ве ар тр ив ри ем ас ме ин ло ис ог од мо ед пе ве ие ми ир ты че ый вы ес сн да ое лю юб бо ви ет ус ск ая ки ий ыи ез зд ит жа ие та зы зи ик ку му уз ык ка"

// Build once on the first legacy input. Avoid repeatedly scanning the
// frequency lists when a long lyrics file fits several code pages.
var commonRunes = sync.OnceValue(func() map[rune]struct{} {
	set := make(map[rune]struct{}, 640)
	for _, r := range commonHan + commonHangul {
		set[r] = struct{}{}
	}
	return set
})

func guessLegacy(b []byte) string {
	// A long ASCII header says nothing about the encoding. Start at the
	// first high byte and never transcode an entire document per candidate.
	i := 0
	for i < len(b) && b[i] < 128 {
		i++
	}
	if i == len(b) {
		return "UTF-8"
	}
	const sample = 4096
	end := min(len(b), i+sample)
	src := b[max(0, i-1):end]
	scratch := make([]byte, 3*len(src)+8)
	best, bestScore := "GB18030", -1<<30
	for _, name := range [...]string{"GB18030", "Big5", "Shift JIS", "EUC-JP", "EUC-KR", "Windows-1251", "KOI8-R", "CP866", "Windows-1252"} {
		d := Codec(name).NewDecoder()
		n, _, err := d.Transform(scratch, src, end == len(b))
		if (err != nil && !(end < len(b) && err == transform.ErrShortSrc)) || bytes.Contains(scratch[:n], []byte("\ufffd")) {
			continue
		}
		if s := plausibility(scratch[:n], name) + primaryRanges(src, name); s > bestScore {
			best, bestScore = name, s
		}
	}
	return best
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
				score += 4
			}
		case "GB18030":
			if lead >= 0xb0 && lead <= 0xd7 && trail >= 0xa1 {
				score += 2
			}
			if trail >= '0' && trail <= '9' && len(b) >= 2 {
				score += 12
				b = b[2:]
			}
		case "Big5":
			if lead >= 0xa4 && lead <= 0xc6 {
				score += 2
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
	var run int
	var pair [4]byte
	for len(text) > 0 {
		r, n := utf8.DecodeRune(text)
		text = text[n:]
		cyrillic := r >= 'А' && r <= 'я' || r == 'ё' || r == 'Ё'
		if !cyrillic {
			run = 0
		}
		switch {
		case r < 128:
		case r >= 0x4e00 && r <= 0x9fff:
			score += 2
			if _, ok := common[r]; ok {
				score += 8
			}
			if name == "EUC-KR" {
				score -= 3
			}
		case r >= 0x3041 && r <= 0x30ff:
			if name == "Shift JIS" || name == "EUC-JP" {
				score += 11
			} else {
				score += 2
			}
		case r >= 0xac00 && r <= 0xd7a3:
			// Several uncommon syllables in a row often come from the same
			// byte range as ordinary GB2312 text. Require language evidence.
			if _, ok := common[r]; ok {
				score += 12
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
		case name == "Windows-1252":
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
