package media

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Readers verify layout and recover embedded tags before consulting any
// existing companion. The same parser checks the staged file on either path.
type extraReader func(*os.File, *Record, []byte) error

var extraReaders = func() map[string]extraReader {
	readers := map[string]extraReader{
		"au": readAU, "snd": readAU, "voc": readVOC,
		"amr": readAMR, "awb": readAMR,
		"ac3": readSurround, "eac3": readSurround, "ec3": readSurround, "dts": readSurround,
		"adx": readADX,
		"ofr": readLegacyAudio, "ofs": readLegacyAudio, "la": readLegacyAudio,
		"rka": readLegacyAudio, "rk": readLegacyAudio, "bonk": readLegacyAudio,
		"shn": readShorten, "vqf": readTwinVQ, "acm": readLegacyAudio,
		"8svx": readVoiceIFF, "16sv": readVoiceIFF, "iff": readVoiceIFF,
		"c2": readDictation, "dss": readDictation, "ds2": readDictation, "aea": readDictation,
		"gsm": readVoice, "ilbc": readVoice, "lc3": readVoice,
		"sbc": readSBC, "msbc": readSBC, "qoa": readQOA,
		"loas": readLATM, "latm": readLATM,
		"mlp": readMLP, "thd": readMLP, "truehd": readMLP, "ac4": readAC4,
		"dtshd": readDTSHD, "dtsma": readDTSHD, "dtshr": readDTSHD, "spdif": readSPDIF,
		"mod": readModule, "xm": readModule, "it": readModule, "s3m": readModule, "mtm": readModule,
		"mptm": readModule, "nst": readModule, "wow": readModule,
		"669": readTracker, "stm": readTracker, "stx": readTracker, "far": readTracker,
		"ptm": readTracker, "amf": readTracker, "ult": readTracker, "gdm": readTracker,
		"imf": readTracker, "ice": readTracker, "mtn": readTracker, "digi": readTracker,
		"mdl": readTracker, "dtm": readTracker, "dbm": readTracker, "okt": readTracker,
		"emod": readTracker, "psm": readPSM, "med": readMED, "mmd0": readMED, "mmd1": readMED,
		"mmd2": readMED, "mmd3": readMED,
		"nsf": readGameMusic, "nsfe": readNSFE, "gbs": readGameMusic, "spc": readGameMusic, "sid": readGameMusic,
		"vgm": readVGM, "vgz": readVGM,
		"ay": readChip, "hes": readChip, "kss": readChip, "gym": readChip, "sap": readChip,
		"bfstm": readNintendo, "bcstm": readNintendo, "brstm": readNintendo,
		"bfwav": readNintendo, "bcwav": readNintendo, "brwav": readNintendo,
		"fwav": readNintendo, "cwav": readNintendo, "rwav": readNintendo, "bwav": readNintendo,
		"hca": readHCA, "fsb": readBank,
		"vag": readGameStream, "xvag": readGameStream, "kvag": readGameStream, "aud": readGameStream,
		"ast": readGameStream, "alp": readGameStream, "tun": readGameStream, "apm": readGameStream,
		"msf": readGameStream, "rsd": readGameStream,
		"at3": readPortableRIFF, "at3p": readPortableRIFF, "at9": readPortableRIFF,
		"atrac": readPortableRIFF, "atrac3": readPortableRIFF, "qcp": readPortableRIFF,
		"xma": readPortableRIFF, "xma2": readPortableRIFF, "xwma": readPortableRIFF,
		"oma": readOMA, "aa3": readOMA, "omg": readOMA,
		"mmf": readSMAF, "smaf": readSMAF, "ra": readReal, "rm": readReal,
	}
	for format := range psfVersions {
		if format != dreamcast {
			readers[strings.ToLower(format)] = readPSF
		}
	}
	for format := range studioReaders {
		readers[strings.ToLower(format)] = readStudio
	}
	return readers
}()

// Records use upper-case format names. Build this index once so even the
// common FLAC/MP3 path doesn't allocate a lower-case copy per lookup.
var extraFormats = func() map[string]extraReader {
	m := make(map[string]extraReader, len(extraReaders))
	for ext, read := range extraReaders {
		m[strings.ToUpper(ext)] = read
	}
	for ext := range rawPCMInputs {
		m[strings.ToUpper(ext)] = rawPCMSource
	}
	m[RawPCM] = rawPCMSource
	m[dreamcast] = readPSF
	return m
}()

func (r *Record) readExtra(f *os.File, reader extraReader, full bool, side string) error {
	head, err := readAt(f, 0, min(8192, r.Size))
	if err != nil {
		return err
	}
	if err = reader(f, r, head); err != nil {
		return err
	}
	if r.EmbeddedFields() == "APEv2" {
		if err = readAPE(f, r, full); err != nil {
			return err
		}
	}
	if err = r.bindSidecar(f, full, side, []byte(r.Codec), head); err == nil && r.Format == RawPCM {
		_, err = r.rawPCMParams(false)
	}
	return err
}

func headerAt(f *os.File, head []byte, offset, size int64) ([]byte, error) {
	if offset >= 0 && size >= 0 && offset <= int64(len(head))-size {
		return head[offset : offset+size], nil
	}
	return readAt(f, offset, size)
}

func audioExtensions() []string {
	base := strings.Fields("mp3 flac m4a m4b mp4 m4p aac wav wave rifx rf64 bw64 w64 dsf dff dsd dsdiff iso aif aiff aifc ogg oga opus spx wma asf ape wv mpc tta mp2 tak caf adts bwf fla alac m4r mp4a mp1 mpa mpga vorbis mka webm weba 3ga 3gp 3g2")
	return slices.Concat(base, slices.Sorted(maps.Keys(extraReaders)), slices.Sorted(maps.Keys(rawPCMInputs)))
}

// A nil reader with a present key means a regular built-in or TagLib
// format. The same lookup checks support and selects a specialized reader.
var audioTypes = func() map[string]extraReader {
	types := make(map[string]extraReader, len(Extensions))
	for _, ext := range Extensions {
		types[ext] = extraReaders[ext]
	}
	for ext := range rawPCMInputs {
		types[ext] = rawPCMSource
	}
	return types
}()

func extension(path string) string {
	return strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
}
