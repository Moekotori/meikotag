//go:build !windows

package organize

import "errors"

func convertHan(string, bool) (string, error) {
	return "", errors.New("当前系统不支持 Windows 繁简转换")
}
