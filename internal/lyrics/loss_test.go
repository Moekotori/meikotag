package lyrics

import (
	"strings"
	"testing"
)

func TestNamedTimingMustPersist(t *testing.T) {
	const key = "LYRICS:STAGE"
	b, err := OpenSheet(map[string][]string{key: {"[00:00.500]line 1\n[00:03.000]line 2", "other"}}, 9000, key)
	if err != nil {
		t.Fatal(err)
	}
	b.Cues[0].End = 1800
	if _, err = b.Patch(); err == nil || !strings.Contains(err.Error(), "行尾") {
		t.Fatal("discarded end", err)
	}
	if len(b.Losses("LRC")) == 0 {
		t.Fatal("missing loss warning")
	}
	b.Mode = EchoJSON
	tags, err := b.Patch()
	if err != nil || len(tags[key]) != 2 || tags[key][1] != "other" {
		t.Fatal(err, tags)
	}
	reread, err := OpenSheet(tags, 9000, key)
	if err != nil || reread.Cues[0].End != 1800 {
		t.Fatal("round trip", err, tags)
	}
}
