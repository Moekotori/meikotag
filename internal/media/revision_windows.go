package media

import (
	"encoding/binary"
	"golang.org/x/sys/windows"
	"os"
	"unsafe"
)

// Windows ChangeTime advances on edits even if a tagger restores LastWriteTime.
// FileIndex also distinguishes a replacement at the same path.
func fileToken(path string) string {
	f, e := os.Open(path)
	if e != nil {
		return ""
	}
	defer f.Close()
	_, token := keyAndToken(f)
	return token
}
func keyAndToken(f *os.File) (string, string) {
	h := windows.Handle(f.Fd())
	var basic struct {
		Created, Accessed, Written, Changed int64
		Attr, Padding                       uint32
	}
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandleEx(h, windows.FileBasicInfo, (*byte)(unsafe.Pointer(&basic)), uint32(unsafe.Sizeof(basic))) != nil || basic.Changed <= 0 || windows.GetFileInformationByHandle(h, &info) != nil {
		return fileKey(f), ""
	}
	var b [20]byte
	binary.LittleEndian.PutUint32(b[:], info.VolumeSerialNumber)
	binary.LittleEndian.PutUint32(b[4:], info.FileIndexHigh)
	binary.LittleEndian.PutUint32(b[8:], info.FileIndexLow)
	binary.LittleEndian.PutUint64(b[12:], uint64(basic.Changed))
	return keyFromInfo(info), string(b[:])
}

// DiffersOnlyByCreationTime checks for the one part of a staged key that
// Windows can change when replacing an open file. Callers must also verify
// the entire change token against the saved completion.
func (r Record) DiffersOnlyByCreationTime(staged string) bool {
	const keySize, refSize = 20, 12
	return len(staged) == keySize && len(r.FileKey) == keySize && len(r.token) == keySize &&
		staged != r.FileKey && staged[:refSize] == r.FileKey[:refSize] && r.token[:refSize] == r.FileKey[:refSize]
}

// Modification times and file sizes alone are not evidence of identity.
func fileKey(f *os.File) string {
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info) != nil {
		return ""
	}
	return keyFromInfo(info)
}
func keyFromInfo(info windows.ByHandleFileInformation) string {
	if info.FileIndexHigh == 0 && info.FileIndexLow == 0 || info.NumberOfLinks > 1 {
		return ""
	}
	var b [20]byte
	binary.LittleEndian.PutUint32(b[:], info.VolumeSerialNumber)
	binary.LittleEndian.PutUint32(b[4:], info.FileIndexHigh)
	binary.LittleEndian.PutUint32(b[8:], info.FileIndexLow)
	binary.LittleEndian.PutUint32(b[12:], info.CreationTime.LowDateTime)
	binary.LittleEndian.PutUint32(b[16:], info.CreationTime.HighDateTime)
	return string(b[:])
}
