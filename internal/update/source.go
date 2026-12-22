package update

import (
	"errors"
	"net/url"
	"strings"
)

// Only the ZIP travels through a mirror. Its expected digest, size and
// version must come from the official Releases API independently.
const (
	Direct   = "github"
	ProxyCom = "gh-proxy.com"
	ProxyOrg = "gh-proxy.org"
	Custom   = "custom"
)

type Source struct {
	ID, Prefix string
}

func (s Source) base() (string, error) {
	switch s.ID {
	case "", Direct:
		return "", nil
	case ProxyCom, ProxyOrg:
		return "https://" + s.ID + "/", nil
	case Custom:
		raw := strings.TrimSpace(s.Prefix)
		u, err := url.Parse(raw)
		if err == nil && len(raw) <= 512 && u.Scheme == "https" && u.Hostname() != "" && u.User == nil &&
			!strings.ContainsAny(raw, "?#\\ \t\r\n") && !strings.Contains(u.Path, "://") {
			return strings.TrimRight(u.String(), "/") + "/", nil
		}
	}
	return "", errors.New("请填写 HTTPS 镜像前缀，不含账号、参数或 GitHub 文件链接")
}

func (s Source) Valid() bool {
	_, err := s.base()
	return err == nil
}

func (r Release) downloadURL(s Source) (string, error) {
	prefix, err := s.base()
	if err != nil {
		return "", err
	}
	return prefix + Releases + "/download/v" + r.Version + "/" + assetName, nil
}
