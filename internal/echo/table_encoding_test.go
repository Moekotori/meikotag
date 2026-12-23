package echo

import (
	"testing"

	"meikotag/internal/charset"
)

func TestTableLegacyAndUnicode(t *testing.T) {
	for name, title := range map[string]string{"GB18030": "旧歌夜空", "Shift JIS": "君の名は", "Big5": "繁體音樂", "UTF-16 LE": "花🌻", "UTF-32 BE": "花🌻", "Windows-1251": "Привет мир"} {
		raw, e := charset.Codec(name).NewEncoder().String("trackId\ttitle\r\n123\t" + title + "\r\n")
		rows, err := DecodeTable([]byte(raw))
		if e != nil || err != nil || len(rows) != 1 || rows[0].ID != "123" || rows[0].Tags.First("TITLE") != title {
			t.Fatal(name, rows, e, err)
		}
	}
}
