package release

import (
	"errors"
	"net/http"
	"net/url"
	"path"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const InternetSettings = "Software\\Microsoft\\Windows\\CurrentVersion\\Internet Settings"

func systemProxy(req *http.Request) (*url.URL, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, InternetSettings, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer key.Close()
	enabled, _, err := key.GetIntegerValue("ProxyEnable")
	if errors.Is(err, registry.ErrNotExist) || err == nil && enabled == 0 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	server, _, err := key.GetStringValue("ProxyServer")
	if err != nil {
		return nil, err
	}
	except, _, err := key.GetStringValue("ProxyOverride")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return nil, err
	}
	return manualProxy(server, except, req.URL.Hostname())
}

func manualProxy(server, except, host string) (*url.URL, error) {
	for pattern := range strings.SplitSeq(strings.ToLower(except), ";") {
		if match, _ := path.Match(strings.TrimSuffix(strings.TrimSpace(pattern), ":443"), strings.ToLower(host)); match {
			return nil, nil
		}
	}
	if strings.Contains(server, "=") {
		found := false
		for pair := range strings.SplitSeq(server, ";") {
			scheme, addr, ok := strings.Cut(pair, "=")
			if ok && strings.EqualFold(strings.TrimSpace(scheme), "https") {
				server = addr
				found = true
				break
			}
		}
		if !found {
			return nil, nil
		}
	}
	server = strings.TrimSpace(server)
	if !strings.Contains(server, "://") {
		server = "http://" + server
	}
	p, err := url.Parse(server)
	if err != nil || p.Hostname() == "" || p.User != nil || p.Path != "" || p.RawQuery != "" || p.Fragment != "" || p.Scheme != "http" && p.Scheme != "https" {
		return nil, errors.New("invalid system proxy")
	}
	return p, nil
}
