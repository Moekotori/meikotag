package update

import "testing"

func TestDesktopPackages(t *testing.T) {
	for _, c := range []struct{ system, arch, want string }{
		{"windows", "amd64", "MeikoTag-windows-x64.zip"},
		{"darwin", "arm64", "MeikoTag-macos-universal.zip"},
		{"darwin", "amd64", "MeikoTag-macos-universal.zip"},
		{"linux", "amd64", "MeikoTag-linux-x64.tar.gz"},
		{"linux", "arm64", "MeikoTag-linux-arm64.tar.gz"},
	} {
		if got := installedPackage(c.system, c.arch, "/home/user/meikotag"); got != c.want {
			t.Fatal(got)
		}
	}
	for arch, want := range map[string]string{"amd64": "MeikoTag-linux-x64.deb", "arm64": "MeikoTag-linux-arm64.deb"} {
		if got := installedPackage("linux", arch, "/usr/lib/meikotag/meikotag"); got != want {
			t.Fatal(got)
		}
	}
}
