//go:build !windows && !linux && !darwin

package organize

import "errors"

func convertHan(string, bool) (string, error) {
	return "", errors.New("当前构建不支持繁简转换")
}
