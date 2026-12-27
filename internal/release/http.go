package release

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Leovikii/sing-man/internal/configuration"
)

type proxyKey struct{}

type routes struct{ direct, proxy *http.Transport }

func (r routes) CloseIdleConnections() {
	r.direct.CloseIdleConnections()
	r.proxy.CloseIdleConnections()
}

func (r routes) RoundTrip(req *http.Request) (*http.Response, error) {
	switch strings.ToLower(req.URL.Hostname()) {
	case "api.github.com", "github.com", "raw.githubusercontent.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com", "github-releases.githubusercontent.com", "gh-proxy.org":
	default:
		return nil, configuration.ErrAddressScope
	}
	if req.URL.Port() != "" && req.URL.Port() != "443" {
		return nil, configuration.ErrAddressScope
	}
	proxy, err := systemProxy(req)
	if err != nil {
		return nil, errors.New("invalid system proxy settings")
	}
	if proxy == nil {
		return r.direct.RoundTrip(req)
	}
	// Only the configured proxy can receive a private dial. Redirects re-enter RoundTrip.
	return r.proxy.RoundTrip(req.WithContext(context.WithValue(req.Context(), proxyKey{}, proxy)))
}

func Client(extra []byte, privateSource *url.URL) (*http.Client, error) {
	var roots *x509.CertPool
	if extra != nil {
		var err error
		roots, err = x509.SystemCertPool()
		if err != nil {
			return nil, err
		}
		if !roots.AppendCertsFromPEM(extra) {
			return nil, errors.New("invalid local release CA")
		}
	}
	t := &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		DialContext: configuration.PublicDialer(func(host, port string) bool {
			if privateSource == nil || !strings.EqualFold(host, privateSource.Hostname()) {
				return false
			}
			expected := privateSource.Port()
			if expected == "" {
				expected = "443"
			}
			return port == expected
		}),
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		IdleConnTimeout:       30 * time.Second,
	}
	client := &http.Client{Transport: t, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || req.URL.Scheme != "https" || req.URL.Hostname() == "" || req.URL.User != nil {
			return errors.New("release redirect rejected")
		}
		return nil
	}}
	if privateSource == nil && extra == nil {
		p := t.Clone()
		p.DialContext = (&net.Dialer{Timeout: 8 * time.Second}).DialContext
		p.Proxy = func(req *http.Request) (*url.URL, error) {
			return req.Context().Value(proxyKey{}).(*url.URL), nil
		}
		client.Transport = routes{t, p}
	}
	return client, nil
}

func Open(ctx context.Context, client *http.Client, address string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil || req.URL.Scheme != "https" || req.URL.Hostname() == "" || req.URL.User != nil {
		return nil, errors.New("invalid HTTPS release request")
	}
	req.Header.Set("User-Agent", "Sing-Man")
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, configuration.ErrAddressScope) {
			return nil, configuration.ErrAddressScope
		}
		var n net.Error
		if errors.As(err, &n) && n.Timeout() {
			return nil, errors.New("connection timed out")
		}
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		var proxyErr *net.OpError
		if errors.As(err, &proxyErr) && proxyErr.Op == "proxyconnect" {
			return nil, errors.New("system proxy connection failed")
		}
		return nil, errors.New(configuration.PublicLog(err.Error()))
	}
	return resp, nil
}

func Download(ctx context.Context, client *http.Client, address, path string, size int64, sum string, progress io.Writer, flags int) (err error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	resp, err := Open(ctx, client, address)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength >= 0 && resp.ContentLength != size {
		return errors.New("package size mismatch")
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|flags, 0600)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, file.Close())
		if err != nil {
			err = errors.Join(err, os.Remove(path))
		}
	}()
	digest := sha256.New()
	out := io.MultiWriter(file, digest)
	if progress != nil {
		out = io.MultiWriter(out, progress)
	}
	n, err := io.Copy(out, io.LimitReader(resp.Body, size+1))
	if err != nil {
		return err
	}
	if n != size {
		return errors.New("package size mismatch")
	}
	if hex.EncodeToString(digest.Sum(nil)) != sum {
		return errors.New("package checksum mismatch")
	}
	return file.Sync()
}
