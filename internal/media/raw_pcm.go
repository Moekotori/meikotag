package media

import (
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
)

const RawPCM = "PCM RAW"

var rawSampleFormats = strings.Fields("S16LE S16BE S24LE S24BE S32LE S32BE S64LE S64BE S8 U8 U16LE U16BE U24LE U24BE U32LE U32BE U64LE U64BE F32LE F32BE F64LE F64BE ALAW MULAW")

var rawPCMInputs = func() map[string]string {
	m := map[string]string{"pcm": "", "lpcm": "", "raw": "", "ulaw": "MULAW", "g711a": "ALAW", "g711u": "MULAW"}
	for _, name := range rawSampleFormats {
		m[strings.ToLower(name)] = name
	}
	return m
}()

func RawSampleFormats() []string       { return slices.Clone(rawSampleFormats) }
func RawSampleHint(path string) string { return rawPCMInputs[extension(path)] }

// Headerless data, in particular camera .raw files, must not be guessed
// during folder scans. Existing companions still go through the normal
// source fingerprint check. Explicit file selections allow initial setup.
func ScanCandidate(path string, explicit bool) bool {
	ext := extension(path)
	reader, ok := audioTypes[ext]
	if !ok || explicit || reader == nil {
		return ok
	}
	if _, raw := rawPCMInputs[ext]; raw {
		fi, e := os.Lstat(TagPath(path))
		return e == nil && fi.Mode().IsRegular()
	}
	return true
}

func rawPCMSource(_ *os.File, r *Record, b []byte) error {
	if len(b) < 10 {
		return errLayout
	}
	r.Format, r.Codec = RawPCM, "PCM"
	return nil
}

// Always start from the current tags. A cleared control must never reuse
// the previous playback settings cached in the record.
func (r *Record) rawPCMParams(play bool) (*PCMDecoder, error) {
	for _, key := range []string{"PCM_FORMAT", "PCM_RATE", "PCM_CHANNELS"} {
		if len(r.Tags[key]) > 1 {
			return nil, errors.New("裸 PCM 参数只能有一个值")
		}
	}
	format := strings.ToUpper(r.Tags.First("PCM_FORMAT"))
	if format == "" {
		format = RawSampleHint(r.Path)
	}
	r.Rate, r.Channels, r.Bits, r.Millis, r.Kbps = 0, 0, 0, 0, 0
	if v := r.Tags.First("PCM_RATE"); v != "" {
		n, e := strconv.Atoi(v)
		if e != nil || n < 1 || n > 768000 {
			return nil, errors.New("裸 PCM 采样率应为 1 至 768000 Hz")
		}
		r.Rate = n
	}
	if v := r.Tags.First("PCM_CHANNELS"); v != "" {
		n, e := strconv.Atoi(v)
		if e != nil || n < 1 || n > 32 {
			return nil, errors.New("裸 PCM 声道数应为 1 至 32")
		}
		r.Channels = n
	}
	if format != "" && !slices.Contains(rawSampleFormats, format) {
		return nil, errors.New("无法识别裸 PCM 采样格式")
	}
	if play && (format == "" || r.Channels == 0 || r.Rate == 0) {
		return nil, errors.New("请先在「文件」页选择裸 PCM 的采样格式、采样率和声道布局")
	}
	if format == "" {
		return nil, nil
	}
	r.Codec = format
	d := &PCMDecoder{codec: 1, order: le, rate: r.Rate, channels: r.Channels}
	switch format {
	case "ALAW":
		d.bits, d.codec = 8, 6
	case "MULAW":
		d.bits, d.codec = 8, 7
	default:
		d.bits, _ = strconv.Atoi(strings.TrimRight(format[1:], "LEB"))
		if strings.HasSuffix(format, "BE") {
			d.order = be
		}
		switch format[0] {
		case 'U':
			if d.bits > 8 {
				d.codec = unsignedPCM
			}
		case 'S':
			d.signed8 = true
		case 'F':
			d.codec = 3
		}
	}
	r.Bits = d.bits
	if r.Channels == 0 {
		return nil, nil
	}
	d.block = d.bits * d.channels / 8
	if d.block == 0 || r.Size < int64(d.block) || r.Size%int64(d.block) != 0 {
		return nil, errors.New("文件长度与裸 PCM 的采样格式和声道数不匹配")
	}
	d.add(0, r.Size)
	if r.Rate > 0 {
		r.Millis = sampleTime(d.Len(), r.Rate)
		r.Kbps = r.Bits * r.Channels * r.Rate / 1000
	}
	return d, nil
}

func OpenRawPCM(r Record) (*PCMDecoder, error) {
	if r.Format != RawPCM {
		return nil, errPCM
	}
	if r.Tags == nil {
		var err error
		r, err = Read(r.Path)
		if err != nil {
			return nil, err
		}
		if r.Format != RawPCM {
			return nil, errPCM
		}
	}
	d, e := r.rawPCMParams(true)
	if e != nil {
		return nil, e
	}
	f, e := os.Open(r.Path)
	if e != nil {
		return nil, e
	}
	if s, e := regularStamp(f.Stat()); e != nil || s != r.Stamp {
		f.Close()
		return nil, ErrChanged
	}
	d.f = f
	return d, nil
}
