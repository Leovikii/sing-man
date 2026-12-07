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

// Keep special-use, translated, and documentation networks out of public subscriptions.
var specialSubscriptionNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("::/96"),
	netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("100::/64"), netip.MustParsePrefix("100:0:0:1::/64"),
	netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("3fff::/20"),
	netip.MustParsePrefix("5f00::/16"), netip.MustParsePrefix("fec0::/10"),
}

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
	if !address.IsGlobalUnicast() || address.IsPrivate() || address.Zone() != "" {
		return false
	}
	for _, network := range specialSubscriptionNetworks {
		if network.Contains(address) {
			return false
		}
	}
	return true
}

// PublicDialer resolves and connects to the same validated address. Exceptions
// belong to the caller, which can restrict them to an explicitly trusted origin.
func PublicDialer(allowPrivate func(host, port string) bool) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, destination string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(destination)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		dialer := net.Dialer{Timeout: 2 * time.Second}
		for _, address := range addresses {
			if !PublicSubscriptionAddress(address) && (allowPrivate == nil || !allowPrivate(host, port)) {
				continue
			}
			if conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(address.String(), port)); err == nil {
				return conn, nil
			}
		}
		return nil, errors.New("host unavailable or outside the allowed address scope")
	}
}

func DownloadSubscription(ctx context.Context, source string, roots *x509.CertPool, allowedHosts []string) ([]byte, error) {
	address, err := SubscriptionURL(source)
	if err != nil {
		return nil, err
	}
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		DialContext:     PublicDialer(func(host, _ string) bool { return slices.Contains(allowedHosts, host) }),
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
