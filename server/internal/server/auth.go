package server

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Leovikii/sing-man/server/internal/store"
)

const cookieName = "__Host-sing-man"
const sessionDuration = 12 * time.Hour

type Site struct {
	Bind         string   `json:"bind"`
	Names        []string `json:"names"`
	Salt         []byte   `json:"salt"`
	PasswordHash []byte   `json:"passwordHash"`
	SessionKey   []byte   `json:"sessionKey"`
}

func Setup(dir, bind, password string, names []string, gid int) error {
	if _, err := os.Lstat(filepath.Join(dir, "host.json")); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return err
		}
		return errors.New("panel is already initialized")
	}
	host, err := bindHost(bind)
	if err != nil {
		return err
	}
	if err := CheckListener(bind); err != nil {
		return err
	}
	site := Site{Bind: bind, Names: managementNames(host, names, true)}
	if err := site.ResetPassword(password); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	if err := os.Chown(dir, -1, gid); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o750); err != nil {
		return err
	}
	certificate := filepath.Join(dir, "https.crt")
	key := filepath.Join(dir, "https.key")
	if _, err := os.Stat(certificate); errors.Is(err, os.ErrNotExist) {
		if err := generateTLS(site.Names, certificate, key); err != nil {
			return err
		}
	}
	if err := site.CheckCertificate(certificate, key); err != nil {
		return err
	}
	for _, path := range []string{certificate, key} {
		if err := os.Chown(path, -1, gid); err != nil {
			return err
		}
		if err := os.Chmod(path, 0o640); err != nil {
			return err
		}
	}
	file := filepath.Join(dir, "host.json")
	if err := store.WriteJSON(file, site); err != nil {
		return err
	}
	if err := os.Chown(file, -1, gid); err != nil {
		return err
	}
	return os.Chmod(file, 0o640)
}

func bindHost(bind string) (string, error) {
	host, port, err := net.SplitHostPort(bind)
	if err != nil {
		return "", errors.New("provide a management IP and HTTPS port")
	}
	address, err := netip.ParseAddr(host)
	if err != nil || address.IsMulticast() || address.Zone() != "" {
		return "", errors.New("bind must contain a valid unicast or wildcard IP")
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return "", errors.New("invalid port")
	}
	return host, nil
}

func CheckListener(bind string) error {
	_, port, err := net.SplitHostPort(bind)
	if err != nil {
		return err
	}
	unprivileged := 1024
	if value, err := os.ReadFile("/proc/sys/net/ipv4/ip_unprivileged_port_start"); err == nil {
		if limit, err := strconv.Atoi(strings.TrimSpace(string(value))); err == nil && limit >= 0 && limit <= 65535 {
			unprivileged = limit
		}
	}
	if number, err := strconv.Atoi(port); err == nil && number < unprivileged {
		return fmt.Errorf("the WebUI service cannot use privileged port %d, choose port %d or higher", number, unprivileged)
	}
	listener, err := net.Listen("tcp", bind)
	if err != nil {
		return err
	}
	return listener.Close()
}

func managementNames(host string, names []string, discover bool) []string {
	address, _ := netip.ParseAddr(host)
	var result []string
	if !address.IsUnspecified() {
		result = append(result, host)
	}
	for _, name := range names {
		name = strings.TrimSpace(name)
		ip, _ := netip.ParseAddr(name)
		if name != "" && !ip.IsUnspecified() && !slicesEqualFold(result, name) {
			result = append(result, name)
		}
	}
	if len(result) != 0 {
		return result
	}
	if discover {
		interfaces, _ := net.InterfaceAddrs()
		for _, addr := range interfaces {
			prefix, err := netip.ParsePrefix(addr.String())
			if err != nil || !prefix.Addr().IsGlobalUnicast() || (address.Is4() && !prefix.Addr().Is4()) {
				continue
			}
			name := prefix.Addr().String()
			if !slicesEqualFold(result, name) {
				result = append(result, name)
			}
		}
	}
	if len(result) == 0 {
		result = append(result, wildcardLoopback(address))
	}
	return result
}

func wildcardLoopback(address netip.Addr) string {
	if address.Is4() {
		return "127.0.0.1"
	}
	return "::1"
}

// Access separates the HTTPS identity from the address used for local health checks.
func (site Site) Access() (authority, dialAddress string, err error) {
	host, err := bindHost(site.Bind)
	if err != nil {
		return "", "", err
	}
	address, _ := netip.ParseAddr(host)
	if !address.IsUnspecified() {
		return site.Bind, site.Bind, nil
	}
	if len(site.Names) == 0 {
		return "", "", errors.New("wildcard listener requires a management name")
	}
	_, port, _ := net.SplitHostPort(site.Bind)
	return net.JoinHostPort(site.Names[0], port), net.JoinHostPort(wildcardLoopback(address), port), nil
}

func (site *Site) SetListener(bind string, names []string) error {
	host, err := bindHost(bind)
	if err != nil {
		return err
	}
	if bind != site.Bind {
		oldHost, oldPort, _ := net.SplitHostPort(site.Bind)
		_, port, _ := net.SplitHostPort(bind)
		oldIP, _ := netip.ParseAddr(oldHost)
		newIP, _ := netip.ParseAddr(host)
		// A wildcard and a specific listener can overlap until the service restarts.
		if port != oldPort || !(oldIP.IsUnspecified() || newIP.IsUnspecified()) {
			if err := CheckListener(bind); err != nil {
				return err
			}
		}
	}
	if names == nil && len(site.Names) > 0 {
		names = site.Names
		oldHost, _, _ := net.SplitHostPort(site.Bind)
		oldIP, _ := netip.ParseAddr(oldHost)
		newIP, _ := netip.ParseAddr(host)
		if !oldIP.IsUnspecified() && !newIP.IsUnspecified() {
			names = names[1:]
		}
	}
	site.Bind, site.Names = bind, managementNames(host, names, false)
	return nil
}

func (site Site) CheckCertificate(certFile, keyFile string) error {
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return err
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return err
	}
	if now := time.Now(); now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return errors.New("management certificate is not currently valid")
	}
	for _, name := range site.Names {
		if err := leaf.VerifyHostname(name); err != nil {
			return err
		}
	}
	return nil
}

func (site *Site) ResetPassword(password string) error {
	if len(password) < 12 || len(password) > 256 {
		return errors.New("password must be 12–256 bytes")
	}
	site.Salt, site.SessionKey = make([]byte, 32), make([]byte, 32)
	rand.Read(site.Salt)
	rand.Read(site.SessionKey)
	site.PasswordHash = passwordHash(password, site.Salt)
	return nil
}

func passwordHash(password string, salt []byte) []byte {
	hash, err := pbkdf2.Key(sha256.New, password, salt, 600000, 32)
	if err != nil {
		panic(err)
	}
	return hash
}

func generateTLS(names []string, certificate, keyFile string) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	template := x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "Sing Man"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(2, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, name := range names {
		if ip := net.ParseIP(name); ip != nil {
			template.IPAddresses = append(template.IPAddresses, ip)
		} else {
			template.DNSNames = append(template.DNSNames, name)
		}
	}
	cert, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		return err
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	if err := store.Write(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}), 0o640); err != nil {
		return err
	}
	return store.Write(certificate, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert}), 0o640)
}

func (site Site) acceptsHost(host string) bool {
	if address, _, err := net.SplitHostPort(host); err == nil {
		host = address
	}
	return slicesEqualFold(site.Names, host)
}

func slicesEqualFold(names []string, host string) bool {
	for _, name := range names {
		if strings.EqualFold(name, host) {
			return true
		}
	}
	return false
}

func (site Site) token(expires time.Time) string {
	expiry := strconv.FormatInt(expires.Unix(), 10)
	mac := hmac.New(sha256.New, site.SessionKey)
	mac.Write([]byte(expiry))
	return expiry + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (site Site) authorized(r *http.Request) bool {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	expiry, _, ok := strings.Cut(cookie.Value, ".")
	seconds, err := strconv.ParseInt(expiry, 10, 64)
	if !ok || err != nil {
		return false
	}
	expires := time.Unix(seconds, 0)
	return time.Now().Before(expires) && hmac.Equal([]byte(cookie.Value), []byte(site.token(expires)))
}
