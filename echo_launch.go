package main

import (
	"encoding/json"
	"errors"
	"io"
)

func echoSelection(r io.Reader) ([]string, error) {
	const limit = 16 << 20
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	var paths []string
	if len(data) > limit || json.Unmarshal(data, &paths) != nil || len(paths) == 0 {
		return nil, errors.New("无法读取 ECHO 选曲，请重新选择")
	}
	return paths, nil
}
