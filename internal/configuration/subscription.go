package configuration

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"time"
)

const MaxSize = 4 << 20

func SubscriptionURL(raw string) (*url.URL, error) {
	address, err := url.Parse(raw)
	if err != nil || address.Scheme != "https" || address.Hostname() == "" || address.User != nil ||
		address.Fragment != "" || len(raw) > 4096 {
		return nil, errors.New("provide an HTTPS subscription URL without credentials")
	}
	return address, nil
}

func PublicSubscriptionAddress(address netip.Addr) bool {
	address = address.Unmap()
	return address.IsGlobalUnicast() && !address.IsPrivate() &&
		!netip.MustParsePrefix("100.64.0.0/10").Contains(address) &&
		!netip.MustParsePrefix("198.18.0.0/15").Contains(address)
}

func DownloadSubscription(ctx context.Context, source string, roots *x509.CertPool, allowedHosts []string) ([]byte, error) {
	address, err := SubscriptionURL(source)
	if err != nil {
		return nil, err
	}
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		DialContext: func(ctx context.Context, network, destination string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(destination)
			if err != nil {
				return nil, err
			}
			addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			dialer := net.Dialer{Timeout: 8 * time.Second}
			for _, address := range addresses {
				if !PublicSubscriptionAddress(address) && !slices.Contains(allowedHosts, host) {
					continue
				}
				if conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(address.String(), port)); err == nil {
					return conn, nil
				}
			}
			return nil, errors.New("subscription host unavailable or outside the allowed address scope")
		},
	}
	defer transport.CloseIdleConnections()
	client := http.Client{Transport: transport, Timeout: 25 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			_, err := SubscriptionURL(req.URL.String())
			req.Header.Set("User-Agent", "sing-box")
			return err
		},
	}
	request, err := http.NewRequestWithContext(ctx, "GET", address.String(), nil)
	if err != nil {
		return nil, errors.New("invalid subscription request")
	}
	request.Header.Set("User-Agent", "sing-box")
	response, err := client.Do(request)
	if err != nil {
		return nil, errors.New("could not download the subscription")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, errors.New("subscription server did not return a configuration")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, MaxSize+1))
	if err != nil || len(data) > MaxSize || !json.Valid(data) {
		return nil, errors.New("subscription response is not a supported JSON configuration")
	}
	return data, nil
}
