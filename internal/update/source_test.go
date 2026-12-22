package update

import "testing"

func TestDownloadSources(t *testing.T) {
	r := Release{Version: "1.2.3"}
	original := "https://github.com/Moekotori/meikotag/releases/download/v1.2.3/MeikoTag-windows-x64.zip"
	for src, prefix := range map[Source]string{
		{ID: Direct}:   "",
		{ID: ProxyCom}: "https://gh-proxy.com/",
		{ID: ProxyOrg}: "https://gh-proxy.org/",
		{ID: Custom, Prefix: " https://mirror.example.com/files/ "}: "https://mirror.example.com/files/",
	} {
		got, err := r.downloadURL(src)
		if err != nil || got != prefix+original {
			t.Errorf("%+v: %q %v", src, got, err)
		}
	}
	for _, v := range []string{"", "http://mirror.invalid/", "https://user:pass@mirror.invalid", "https:///mirror", "https://m.invalid/?key=value", "https://m.invalid/#bad", "https://m.invalid/https://github.com/"} {
		if (Source{ID: Custom, Prefix: v}).Valid() {
			t.Errorf("accepted %q", v)
		}
	}
}
