// Package update handles stable GitHub releases for each desktop platform.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	Project    = "https://github.com/Moekotori/meikotag"
	Releases   = Project + "/releases"
	latest     = "https://api.github.com/repos/Moekotori/meikotag/releases/latest"
	CanInstall = runtime.GOOS == "windows" && runtime.GOARCH == "amd64"
	maxArchive = 128 << 20
)

func packageName(system, arch string) string {
	if system == "darwin" {
		return "MeikoTag-macos-universal.zip"
	}
	if arch == "amd64" {
		arch = "x64"
	}
	if system == "linux" {
		return "MeikoTag-linux-" + arch + ".tar.gz"
	}
	return "MeikoTag-windows-x64.zip"
}

// The Debian launcher is a symlink to this package-private binary.
// os.Executable on Linux reports the target even when launched from the menu.
func installedPackage(system, arch, path string) string {
	name := packageName(system, arch)
	if system == "linux" && path == "/usr/lib/meikotag/meikotag" {
		return strings.TrimSuffix(name, ".tar.gz") + ".deb"
	}
	return name
}

var assetName = func() string {
	var exe string
	if runtime.GOOS == "linux" {
		exe, _ = os.Executable()
	}
	return installedPackage(runtime.GOOS, runtime.GOARCH, exe)
}()

func (r Release) PackageURL() string { return Releases + "/download/v" + r.Version + "/" + assetName }

var ErrNoRelease = errors.New("GitHub 暂无正式版")

type Release struct {
	Version    string
	Highlights []string
	size       int64
	digest     [sha256.Size]byte
}

func (r Release) Size() int64 { return r.size }

// Only display the short, plain-text list maintained in our release notes.
// Links and download targets always come from the fixed repository above.
func highlights(body string) []string {
	var items []string
	active := false
	for line := range strings.Lines(body) {
		line = strings.TrimSpace(line)
		if !active {
			active = line == "### 更新亮点"
			continue
		}
		if strings.HasPrefix(line, "#") {
			break
		}
		item, ok := strings.CutPrefix(line, "- ")
		if !ok || utf8.RuneCountInString(item) > 52 || strings.ContainsAny(item, "[]<>`*") {
			continue
		}
		items = append(items, strings.Clone(item))
		if len(items) == 3 {
			break
		}
	}
	return items
}

func (r Release) Page() string { return Releases + "/tag/v" + r.Version }

var stable = regexp.MustCompile(`^v?(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

func newer(tag, current string) bool {
	a, b := stable.FindStringSubmatch(tag), stable.FindStringSubmatch(current)
	if a == nil || b == nil || !strings.HasPrefix(tag, "v") {
		return false
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return false
}

func get(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "MeikoTag-Updater")
	client := http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		host := req.URL.Hostname()
		sameOrigin := strings.EqualFold(req.URL.Host, via[0].URL.Host)
		githubAsset := url != latest && (host == "github.com" || strings.HasSuffix(host, ".githubusercontent.com"))
		if len(via) >= 5 || req.URL.Scheme != "https" || req.URL.User != nil || (!sameOrigin && !githubAsset) {
			return errors.New("更新地址无效")
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		if url == latest && resp.StatusCode == http.StatusNotFound {
			return nil, ErrNoRelease
		}
		return nil, fmt.Errorf("%s 返回 HTTP %d", req.URL.Hostname(), resp.StatusCode)
	}
	return resp.Body, nil
}

func Check(ctx context.Context, current string) (*Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	body, err := get(ctx, latest)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	return parseRelease(body, current)
}

func parseRelease(body io.Reader, current string) (*Release, error) {
	var info struct {
		Tag               string `json:"tag_name"`
		Body              string
		Draft, Prerelease bool
		Assets            []struct {
			Name, Digest string
			Size         int64
		}
	}
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil || len(data) > limit || json.Unmarshal(data, &info) != nil || !stable.MatchString(info.Tag) || !strings.HasPrefix(info.Tag, "v") {
		return nil, errors.New("无法识别 GitHub 版本信息")
	}
	if info.Draft || info.Prerelease || !newer(info.Tag, current) {
		return nil, nil
	}
	for _, asset := range info.Assets {
		if asset.Name != assetName {
			continue
		}
		digest, ok := strings.CutPrefix(asset.Digest, "sha256:")
		sum, err := hex.DecodeString(digest)
		if !ok || err != nil || len(sum) != sha256.Size || asset.Size <= 0 || asset.Size > maxArchive {
			return nil, errors.New("更新包缺少有效的大小或 SHA-256 校验值")
		}
		return &Release{Version: info.Tag[1:], Highlights: highlights(info.Body), size: asset.Size, digest: [sha256.Size]byte(sum)}, nil
	}
	return nil, fmt.Errorf("该版本缺少 %s", assetName)
}
