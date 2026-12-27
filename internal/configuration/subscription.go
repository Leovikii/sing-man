package configuration

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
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

func interleaveAddresses(addresses []netip.Addr) []netip.Addr {
	if len(addresses) < 2 {
		return addresses
	}
	var first, second []netip.Addr
	for _, a := range addresses {
		if a.Unmap().Is4() == addresses[0].Unmap().Is4() {
			first = append(first, a)
		} else {
			second = append(second, a)
		}
	}
	result := addresses[:0]
	for i := range max(len(first), len(second)) {
		if i < len(first) {
			result = append(result, first[i])
		}
		if i < len(second) {
			result = append(result, second[i])
		}
	}
	return result
}

var ErrAddressScope = errors.New("address outside the allowed public scope")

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
		dialer := net.Dialer{Timeout: 4 * time.Second}
		var dialErr error
		for _, address := range interleaveAddresses(addresses) {
			if !PublicSubscriptionAddress(address) && (allowPrivate == nil || !allowPrivate(host, port)) {
				continue
			}
			if conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(address.String(), port)); err == nil {
				return conn, nil
			} else {
				dialErr = err
			}
		}
		if dialErr != nil {
			return nil, dialErr
		}
		return nil, ErrAddressScope
	}
}

type SubscriptionInfo struct {
	NodeCount    int    `json:"nodeCount,omitempty"`
	SkippedCount int    `json:"skippedCount,omitempty"`
	Used         *int64 `json:"used,omitempty"`
	Total        *int64 `json:"total,omitempty"`
	Expire       *int64 `json:"expire,omitempty"`
}

func userInfo(header string) SubscriptionInfo {
	values := map[string]*int64{}
	for part := range strings.SplitSeq(header, ";") {
		key, value, _ := strings.Cut(part, "=")
		n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err == nil && n >= 0 && n <= 1<<53-1 {
			values[strings.TrimSpace(key)] = &n
		}
	}
	info := SubscriptionInfo{Total: values["total"], Expire: values["expire"]}
	if up, down := values["upload"], values["download"]; up != nil && down != nil && *up+*down <= 1<<53-1 {
		used := *up + *down
		info.Used = &used
	}
	if info.Total != nil && *info.Total == 0 {
		info.Total = nil
	}
	if info.Expire != nil && (*info.Expire == 0 || *info.Expire > 253402300799) {
		info.Expire = nil
	}
	return info
}

func DownloadSubscription(ctx context.Context, source, kind string, desktop bool) ([]byte, SubscriptionInfo, error) {
	transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, DialContext: PublicDialer(nil)}
	defer transport.CloseIdleConnections()
	return downloadSubscription(ctx, source, kind, desktop, transport)
}

func downloadSubscription(ctx context.Context, source, kind string, desktop bool, transport http.RoundTripper) ([]byte, SubscriptionInfo, error) {
	var info SubscriptionInfo
	address, err := SubscriptionURL(source)
	if err != nil {
		return nil, info, err
	}
	if kind != "subscription" && kind != "nodes" {
		return nil, info, errors.New("invalid subscription type")
	}
	client := http.Client{Transport: transport, Timeout: 25 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			_, err := SubscriptionURL(req.URL.String())
			req.Header.Del("Referer")
			req.Header.Set("User-Agent", "sing-box")
			return err
		},
	}
	request, err := http.NewRequestWithContext(ctx, "GET", address.String(), nil)
	if err != nil {
		return nil, info, errors.New("invalid subscription request")
	}
	request.Header.Set("User-Agent", "sing-box")
	response, err := client.Do(request)
	if err != nil {
		return nil, info, Problem{Code: "download", Detail: "could not download the subscription"}
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, info, Problem{Code: "download", Detail: "subscription server did not return a configuration"}
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, MaxSize+1))
	if err != nil || len(data) > MaxSize {
		return nil, info, errors.New("could not read subscription within size limit")
	}
	info = userInfo(response.Header.Get("Subscription-Userinfo"))
	if kind == "nodes" {
		data, info.NodeCount, info.SkippedCount, err = composeNodes(data, desktop)
	} else if !ValidProfileContent(data) {
		err = Problem{Code: "invalid", Detail: "subscription response is not a supported JSON configuration"}
	}
	if err != nil {
		return nil, SubscriptionInfo{}, err
	}
	return data, info, nil
}

func ValidProfileContent(raw []byte) bool {
	if len(raw) > MaxSize || !json.Valid(raw) {
		return false
	}
	return strings.HasPrefix(strings.TrimSpace(string(raw)), "{")
}
