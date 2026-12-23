package update

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const executable = "MeikoTag.exe"

// Install leaves the current process alive. The UI offers a restart only
// when the user is ready and no edit or library operation is pending.
func (r Release) Install(ctx context.Context, source Source, progress func(int)) error {
	download, err := r.downloadURL(source)
	if err != nil {
		return err
	}
	path, err := os.Executable()
	if err != nil {
		return err
	}
	if runtime.GOOS != "windows" || runtime.GOARCH != "amd64" || !strings.EqualFold(filepath.Base(path), executable) {
		return errors.New("请使用 Windows x64 便携版 MeikoTag.exe")
	}
	// Windows path-based Stat may defer looking up the file ID until
	// SameFile. Capture it now, before a concurrent update can replace it.
	current, err := os.Open(path)
	if err != nil {
		return err
	}
	before, err := current.Stat()
	current.Close()
	if err != nil || !before.Mode().IsRegular() {
		return errors.New("无法核对当前程序")
	}
	if version := fileVersion(path); version != "" && !newer("v"+r.Version, version) {
		return errors.New("磁盘上的程序已更新，请重新启动")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	body, err := get(ctx, download)
	if err != nil {
		return err
	}
	defer body.Close()
	return r.install(ctx, path, before, body, progress)
}

func (r Release) install(ctx context.Context, path string, before os.FileInfo, body io.Reader, progress func(int)) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".meikotag-*.zip")
	if err != nil {
		return fmt.Errorf("无法写入程序目录：%w", err)
	}
	defer os.Remove(f.Name())
	defer f.Close()
	hash := sha256.New()
	reader := io.TeeReader(io.LimitReader(body, r.size+1), hash)
	var n int64
	for n < r.size {
		if err := ctx.Err(); err != nil {
			return err
		}
		copied, err := io.CopyN(f, reader, min(512<<10, r.size-n))
		if err != nil {
			return fmt.Errorf("下载未完成：%w", err)
		}
		n += copied
		if progress != nil {
			progress(int(n * 100 / r.size))
		}
	}
	if extra, err := io.Copy(io.Discard, reader); err != nil || extra != 0 || !bytes.Equal(hash.Sum(nil), r.digest[:]) {
		return errors.New("更新包校验失败，已取消安装")
	}
	z, err := zip.NewReader(f, n)
	if err != nil {
		return err
	}
	next, err := os.CreateTemp(dir, ".meikotag-*.exe")
	if err != nil {
		return err
	}
	defer os.Remove(next.Name())
	err = extract(ctx, z, next)
	if err == nil {
		err = next.Sync()
	}
	if closeErr := next.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if !appBinary(next.Name()) {
		return errors.New("更新包中的程序与 MeikoTag 不符")
	}
	if r.Version != "" && fileVersion(next.Name()) != r.Version {
		return errors.New("更新包内的程序版本与正式版标签不符，已保留当前版本")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return replace(path, before, next.Name())
}

func appBinary(path string) bool {
	info, err := buildinfo.ReadFile(path)
	if err != nil || info.Path != "meikotag" {
		return false
	}
	var windows, x64 bool
	for _, setting := range info.Settings {
		switch setting.Key {
		case "GOOS":
			windows = setting.Value == "windows"
		case "GOARCH":
			x64 = setting.Value == "amd64"
		}
	}
	return windows && x64
}

// Never extract paths, documentation or directories supplied by the archive.
func extract(ctx context.Context, z *zip.Reader, out io.Writer) error {
	const limit = 256 << 20
	var entry *zip.File
	for _, item := range z.File {
		if item.Name != executable {
			continue
		}
		if entry != nil || !item.Mode().IsRegular() || item.UncompressedSize64 == 0 || item.UncompressedSize64 > limit {
			return errors.New("更新包中的程序无效")
		}
		entry = item
	}
	if entry == nil {
		return errors.New("更新包缺少 " + executable)
	}
	src, err := entry.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, err := io.CopyN(out, src, 1<<20)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func replace(path string, before os.FileInfo, next string) error {
	backup := path + ".previous"
	if prev, err := os.Lstat(backup); err == nil {
		if !prev.Mode().IsRegular() || !appBinary(backup) {
			return errors.New("旧版备份位置已被占用")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	now, err := os.Lstat(path)
	if err != nil || !now.Mode().IsRegular() || !os.SameFile(before, now) || before.Size() != now.Size() || !before.ModTime().Equal(now.ModTime()) {
		return errors.New("程序文件已变化，请重启后再试")
	}
	if err := os.Rename(path, backup); err != nil {
		return err
	}
	if err := moveNew(next, path); err != nil {
		if undo := moveNew(backup, path); undo != nil {
			return fmt.Errorf("安装失败，旧版保留在 %s：%w", backup, undo)
		}
		return err
	}
	return nil
}
