package main

import (
	"strings"
	"testing"
)

func TestEchoSelection(t *testing.T) {
	for _, bad := range []string{"", "null", "[]", "[", "[]x"} {
		if _, err := echoSelection(strings.NewReader(bad)); err == nil {
			t.Fatal(bad)
		}
	}
	input := "[" + strings.Repeat(`"D:\\音乐 & 旋律\\01.flac",`, 2000) + `"D:\\02.mp3"]`
	paths, err := echoSelection(strings.NewReader(input))
	if err != nil || len(paths) != 2001 || paths[0] != `D:\音乐 & 旋律\01.flac` {
		t.Fatal(len(paths), err)
	}
}
