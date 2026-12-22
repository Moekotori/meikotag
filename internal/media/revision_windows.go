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
	h := windows.Handle(f.Fd())
	var basic struct {
		Created, Accessed, Written, Changed int64
		Attr, Padding                       uint32
	}
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandleEx(h, windows.FileBasicInfo, (*byte)(unsafe.Pointer(&basic)), uint32(unsafe.Sizeof(basic))) != nil || basic.Changed <= 0 || windows.GetFileInformationByHandle(h, &info) != nil {
		return ""
	}
	var b [20]byte
	binary.LittleEndian.PutUint32(b[:], info.VolumeSerialNumber)
	binary.LittleEndian.PutUint32(b[4:], info.FileIndexHigh)
	binary.LittleEndian.PutUint32(b[8:], info.FileIndexLow)
	binary.LittleEndian.PutUint64(b[12:], uint64(basic.Changed))
	return string(b[:])
}

// A rename keeps volume, file index and creation time. Modification times
// and file sizes alone are not evidence of identity.
func fileKey(f *os.File) string {
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info) != nil || info.FileIndexHigh == 0 && info.FileIndexLow == 0 || info.NumberOfLinks > 1 {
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
