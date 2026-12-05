package server

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Leovikii/sing-man/internal/store"
)

const cookieName = "sing-man-session"
const DefaultBind = "[::]:9091"
const sessionDuration = 12 * time.Hour
const MaxRequestBody = 32 << 10

type signInForm struct {
	Password string `json:"password"`
}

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
		return "", errors.New("provide a management IP and HTTP port")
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

// Access returns the advertised authority and the address for local health checks.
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

func (site *Site) ResetPassword(password string) error {
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < 4 {
		return errors.New("password must contain at least 4 characters")
	}
	body, err := json.Marshal(signInForm{Password: password})
	if err != nil || len(body) > MaxRequestBody {
		return errors.New("password cannot fit in the WebUI sign-in request")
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
