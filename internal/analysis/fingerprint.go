package analysis

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"meikotag/internal/decoderpath"
)

type fingerprintOutput struct{ bytes.Buffer }

func (v *fingerprintOutput) Write(data []byte) (int, error) {
	if v.Len()+len(data) > 128<<10 {
		return 0, errors.New("声学指纹输出过长")
	}
	return v.Buffer.Write(data)
}

func localInput(path string) error {
	if !filepath.IsAbs(path) || strings.HasPrefix(filepath.ToSlash(path), "//") {
		return errors.New("请选择本机音频文件")
	}
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() {
		return errors.New("无法读取本地常规文件")
	}
	return nil
}

// Fingerprint decodes locally. Neither the filename nor any audio bytes leave
// this package. The requested duration is the full length, not the 120s sample.
func Fingerprint(ctx context.Context, path string, millis int64) (string, int, error) {
	if err := localInput(path); err != nil {
		return "", 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	fpcalc := decoderpath.FPCalc()
	var cmd *exec.Cmd
	if fpcalc != "" {
		cmd = exec.CommandContext(ctx, fpcalc, "-json", "-length", "120", path)
	} else {
		exe, err := Decoder()
		if err != nil {
			return "", 0, errors.New("请在程序目录安装 fpcalc 或支持 Chromaprint 的 FFmpeg")
		}
		if millis <= 0 {
			return "", 0, errors.New("缺少文件时长，请安装 fpcalc 再试")
		}
		cmd = exec.CommandContext(ctx, exe, "-hide_banner", "-nostdin", "-loglevel", "error", "-xerror", "-protocol_whitelist", "file,pipe", "-i", path, "-map", "0:a:0", "-vn", "-sn", "-dn", "-t", "120", "-ac", "2", "-f", "chromaprint", "-fp_format", "base64", "pipe:1")
	}
	configure(cmd)
	var buf fingerprintOutput
	cmd.Stdout = &buf
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", 0, ctx.Err()
	}
	if err != nil {
		return "", 0, errors.New("无法提取指纹，请检查文件、fpcalc 或 FFmpeg 的 Chromaprint 支持")
	}
	fingerprint, seconds := strings.TrimSpace(buf.String()), int(math.Round(float64(millis)/1000))
	if fpcalc != "" {
		var item struct {
			Fingerprint string
			Duration    float64
		}
		if json.Unmarshal(buf.Bytes(), &item) != nil {
			return "", 0, errors.New("fpcalc 未返回可用数据")
		}
		fingerprint, seconds = item.Fingerprint, int(math.Round(item.Duration))
	}
	if seconds < 3 || len(fingerprint) < 9 {
		return "", 0, errors.New("声音过短或缺少可用指纹")
	}
	return fingerprint, seconds, nil
}
