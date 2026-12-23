//go:build ignore

// Run go run tools/generate-audio-formats.go from the repository root.
// The application does not depend on this documentation tool.
package main

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"strings"

	"meikotag/internal/media"
)

type entry struct{ ext, write, play, note string }

const (
	companion = "独立标签"
	builtin   = "内置"
	ff        = "FFmpeg"
	game      = "vgmstream / FFmpeg"
	chip      = "FFmpeg / ZXTune"
	missing   = "暂缺解码器"
)

var fields = map[string]string{
	"TITLE": "曲名", "ARTIST": "艺人", "ALBUM": "专辑", "DATE": "日期", "GENRE": "流派", "COMPOSER": "作曲",
	"COPYRIGHT": "版权", "ENCODEDBY": "编码者", "TRACKNUMBER": "音轨号", "COMMENT": "备注", "LYRICS": "歌词",
	"LYRICIST": "作词", "ARRANGER": "编曲", "TITLE:ORIGINAL": "原曲名", "ARTIST:ORIGINAL": "原艺人",
	"GAME_SYSTEM": "游戏平台", "GAME_SYSTEM:ORIGINAL": "原游戏平台", "ALBUM:ORIGINAL": "原专辑",
}

func labels(v string) string {
	keys := strings.Fields(v)
	for i, k := range keys {
		if name := fields[k]; name != "" {
			keys[i] = name
		}
	}
	return strings.Join(keys, "、")
}

func describe(ext string) entry {
	r := media.Record{Summary: media.Summary{Format: strings.ToUpper(ext)}, Tags: media.Tags{"TRACKTOTAL": {"1"}}}
	item := entry{ext: ext, write: labels(r.EmbeddedFields())}
	if ext == "iso" || r.ExternalTags() {
		item.write = companion
	}
	if ext == "raw" || ext == "pcm" || ext == "lpcm" || media.RawSampleHint("a."+ext) != "" {
		return entry{ext, companion, "内置，需设参数", "无头 PCM，先指定采样率、声道和样本格式"}
	}
	if media.StudioPCM(r.Format) {
		item.play = builtin
	}
	if r.CanRenderChip() {
		item.play = chip
		item.note = "按文件记录，取可用的首曲"
	}
	if r.SoundProgram() {
		item.play = "ZXTune"
		item.note = "PSF 文本尾标。需要配套库时仅允许经校验的同目录引用"
	}
	switch ext {
	case "3g2", "3ga", "3gp", "alac", "m4a", "m4b", "m4p", "m4r", "mp4", "mp4a":
		item.write, item.play, item.note = "MP4 标签", "内置 / FFmpeg", "未加密，按布局和编码处理。手机录音限单音轨、非分片"
	case "mp3", "mp1", "mp2", "mpa", "mpga", "adts", "aac", "aif", "aifc", "aiff":
		item.write, item.play = "ID3", "内置 / FFmpeg"
		if ext == "mp1" || ext == "mp2" || ext == "mpa" || ext == "mpga" {
			item.play = ff
		}
	case "bw64", "bwf", "rf64", "rifx", "w64", "wav", "wave":
		item.write, item.play, item.note = "ID3 / RIFF 文本", "内置 / FFmpeg", "按容器和采样类型处理，部分布局支持 IMA 或 MS ADPCM"
	case "caf":
		item.write, item.play, item.note = "CAF info", "内置 / FFmpeg", "支持文本和歌词，不写封面"
	case "flac", "fla", "oga", "ogg", "opus", "vorbis", "spx":
		item.write, item.play = "Vorbis Comment", "内置 / FFmpeg"
		if ext == "spx" {
			item.play = ff
		}
	case "ape", "mpc", "tak", "wv":
		item.write, item.play = "APEv2", ff
	case "tta":
		item.write, item.play = "ID3", ff
	case "asf", "wma":
		item.write, item.play = "ASF 标签", ff
	case "mka", "webm", "weba":
		item.write, item.play, item.note = "Matroska 标签", "内置 / FFmpeg", "未加密单音轨，MKA 可写封面"
	case "dff", "dsdiff":
		item.write, item.play, item.note = "ID3", builtin, "DSDIFF，含支持的 DST 压缩帧"
	case "dsf":
		item.write, item.play, item.note = "ID3 或 PSF 文本", "内置 / ZXTune", "DSD 用内置解码，Dreamcast 音源用 ZXTune"
	case "dsd":
		item.write, item.play, item.note = "容器内 ID3", builtin, "仅在识别为 DSF 或 DFF 时写入文件。裸流使用独立标签，需设参数"
	case "iso":
		item.play, item.note = builtin, "仅 SACD 的未加密 DSD 或 DST 音频区，整碟连续试听"
	case "au", "snd", "voc", "8svx", "16sv", "iff", "adx", "kvag", "alp", "qoa", "mmf", "smaf":
		item.play = "内置 / FFmpeg"
		if ext == "mmf" || ext == "smaf" {
			item.note = "仅支持的采样音轨，不能合成所有铃声指令"
		}
	case "dtshd", "dtsma", "dtshr":
		item.play, item.note = ff, "带 DTSHDHDR 的容器可改 FILEINFO，裸流保留独立标签"
	case "ac4":
		item.play, item.note = "LibreMPEG", "需启用 AC-4 解码与重采样。支持的声道会混合为双声道"
	case "dss", "ds2":
		item.play, item.note = "meiko-dss / LibreMPEG / FFmpeg", "按录音模式解码，仅常规 DSS 或 DS2 v3 文本区可写，Grundig 使用独立标签"
	case "ac3", "amr", "awb", "c2", "dts", "eac3", "ec3", "gsm", "ilbc", "latm", "lc3", "loas", "mlp", "msbc", "sbc", "shn", "spdif", "thd", "truehd", "aea", "bonk", "qcp", "ra", "rm", "rk", "rka", "vqf":
		item.play = ff
		if ext == "ra" || ext == "rm" {
			item.note = "RealAudio 3 / 4 或支持的 RealMedia 内容信息区"
		}
		if ext == "bonk" {
			item.note = "仅支持的 ID3 记录和可保留索引的布局"
		}
	case "ofr", "ofs":
		item.play, item.note = "OptimFROG", "需 ofr，可独立解码的主文件"
	case "sid":
		item.play = "ZXTune"
	case "snsf", "minisnsf":
		item.play = "meiko-snsf"
	case "qsf", "miniqsf":
		item.play = "meiko-qsf"
	case "la":
		item.play, item.note = "LA", "LA04 保留的 WAV 文本和 ID3 区。只改可核对长度与跳转表的文件"
	case "acm", "xvag", "at3", "at3p", "at9", "atrac", "atrac3", "xma", "xma2", "xwma", "bcstm", "bcwav", "bfstm", "bfwav", "brstm", "brwav", "cwav", "fwav", "rwav", "hca":
		item.play = game
		if ext == "hca" {
			item.note = "支持未加密的头部备注区"
		}
	case "ast", "bwav", "fsb", "msf", "rsd", "vag", "apm", "aud", "tun", "oma", "aa3":
		item.play = "内置 / " + game
		if ext == "fsb" {
			item.note = "支持单曲音库曲名，按首条声音试听"
		}
	case "omg":
		item.play = "内置 / FFmpeg"
	case "kss":
		item.note = "只改有 INFO 名称区的单曲 KSSX"
	case "hes":
		item.note = "不覆盖可能包含程序的存储区"
	case "okt":
		item.note = "保留乐器和采样名称"
	}
	if item.write == "" || item.play == "" {
		panic("missing coverage for " + ext)
	}
	return item
}

func main() {
	exts := slices.Clone(media.Extensions)
	slices.Sort(exts)
	var body bytes.Buffer
	direct, unavailable := 0, 0
	for i, ext := range exts {
		if i > 0 && ext == exts[i-1] {
			panic("duplicate extension " + ext)
		}
		row := describe(ext)
		if row.write != companion {
			direct++
		}
		if row.play == missing {
			unavailable++
		}
		fmt.Fprintf(&body, "| .%s | %s | %s | %s |\n", row.ext, row.write, row.play, row.note)
	}
	var doc bytes.Buffer
	fmt.Fprintln(&doc, "# 音频标签和试听清单")
	fmt.Fprintln(&doc)
	fmt.Fprintf(&doc, "共 %d 个后缀。%d 个至少有一种布局可以写入原文件，%d 个使用同名 .meikotag 独立标签。", len(exts), direct, len(exts)-direct)
	if unavailable == 0 {
		fmt.Fprint(&doc, "全部后缀均已列出可尝试的试听方式。\n\n")
	} else {
		fmt.Fprintf(&doc, "%d 个后缀暂缺试听解码器。\n\n", unavailable)
	}
	fmt.Fprintln(&doc, "按后缀查找，具体文件以打开后的布局检查为准。写入栏列出原文件可用的标签体系或字段。已有独立标签时继续使用它。若一次修改无法完整放入扩展格式，整次修改采用独立标签。")
	fmt.Fprintln(&doc, "\n试听栏列出可尝试的解码方式。实际能否打开取决于文件的具体编码、版本和本机可用的工具。扫描和读取标签无需外部解码器。参阅[使用指南](../GUIDE.md#文件兼容与恢复)。")
	fmt.Fprintln(&doc)
	fmt.Fprintln(&doc, "| 后缀 | 标签写入 | 试听 | 限制与说明 |\n| --- | --- | --- | --- |")
	doc.Write(body.Bytes())
	if e := os.WriteFile("docs/audio-formats.md", doc.Bytes(), 0644); e != nil {
		panic(e)
	}
	fmt.Printf("%d extensions, %d embedded, %d companion, %d unavailable\n", len(exts), direct, len(exts)-direct, unavailable)
}
