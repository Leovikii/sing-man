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
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Leovikii/sing-man/internal/store"
)

const cookieName = "sing-man-session"
const DefaultBind = "[::]:9091"
const sessionDuration = 12 * time.Hour
const rememberedSession = 30 * 24 * time.Hour
const MaxRequestBody = 32 << 10

type Credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}

type Site struct {
	Bind         string   `json:"bind"`
	PanelPort    int      `json:"panelPort,omitempty"`
	Names        []string `json:"names"`
	Username     string   `json:"username,omitempty"`
	Salt         []byte   `json:"salt"`
	PasswordHash []byte   `json:"passwordHash"`
	SessionKey   []byte   `json:"sessionKey"`
}

var ErrCredentialsExist = errors.New("WebUI credentials already exist")

// InitializeCredentials is called by the worker while it holds the device lock.
func InitializeCredentials(file string, credentials Credentials) (Site, error) {
	site, err := store.Read[Site](file)
	if err != nil {
		return Site{}, err
	}
	if err := site.Validate(); err != nil {
		return Site{}, err
	}
	if !site.NeedsSetup() {
		return site, ErrCredentialsExist
	}
	if err := site.SetCredentials(credentials); err != nil {
		return Site{}, err
	}
	data, err := json.Marshal(site)
	if err != nil {
		return Site{}, err
	}
	return site, store.Replace(file, append(data, '\n'))
}

func Setup(dir, bind string, credentials *Credentials, names []string, gid int) error {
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
	if credentials == nil {
		site.ClearCredentials()
	} else {
		if err := site.SetCredentials(*credentials); err != nil {
			return err
		}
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

func CheckListenerPort(bind string) error {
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
	return nil
}

func CheckListener(bind string) error {
	if err := CheckListenerPort(bind); err != nil {
		return err
	}
	listener, err := net.Listen("tcp", bind)
	if err != nil {
		return err
	}
	return listener.Close()
}

// Prefer a LAN bridge on routers and leave container addresses as fallbacks.
func managementPriority(iface net.Interface) int {
	if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
		return -1
	}
	if iface.Name == "br-lan" {
		return 0
	}
	for _, prefix := range []string{"docker", "veth", "br-", "virbr", "cni", "podman"} {
		if strings.HasPrefix(iface.Name, prefix) {
			return 2
		}
	}
	return 1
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
		interfaces, _ := net.Interfaces()
		slices.SortStableFunc(interfaces, func(a, b net.Interface) int { return managementPriority(a) - managementPriority(b) })
		for _, iface := range interfaces {
			if managementPriority(iface) < 0 {
				continue
			}
			addrs, _ := iface.Addrs()
			for _, addr := range addrs {
				prefix, err := netip.ParsePrefix(addr.String())
				if err != nil || !prefix.Addr().IsGlobalUnicast() || address.Is4() && !prefix.Addr().Is4() {
					continue
				}
				name := prefix.Addr().String()
				if !slicesEqualFold(result, name) {
					result = append(result, name)
				}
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

func validUsername(username string) bool {
	return username != "" && len(username) <= 64 && utf8.ValidString(username) && strings.IndexFunc(username, func(character rune) bool {
		return !unicode.IsGraphic(character) || unicode.IsSpace(character)
	}) < 0
}

func (site Site) NeedsSetup() bool {
	return site.Username == "" && len(site.Salt) == 0 && len(site.PasswordHash) == 0
}

func (site *Site) ClearCredentials() {
	site.Username, site.Salt, site.PasswordHash = "", nil, nil
	site.SessionKey = make([]byte, 32)
	rand.Read(site.SessionKey)
}

func ValidateCredentials(credentials Credentials) error {
	username, password := strings.TrimSpace(credentials.Username), credentials.Password
	if !validUsername(username) {
		return errors.New("provide a username of up to 64 bytes without whitespace")
	}
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < 4 {
		return errors.New("password must contain at least 4 characters")
	}
	body, err := json.Marshal(Credentials{Username: username, Password: password, Remember: true})
	if err != nil || len(body) > MaxRequestBody {
		return errors.New("password cannot fit in the WebUI sign-in request")
	}
	return nil
}

func (site *Site) SetCredentials(credentials Credentials) error {
	if err := ValidateCredentials(credentials); err != nil {
		return err
	}
	site.ClearCredentials()
	site.Username, site.Salt = strings.TrimSpace(credentials.Username), make([]byte, 32)
	rand.Read(site.Salt)
	site.PasswordHash = passwordHash(credentials.Password, site.Salt)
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
	} else if address, ok := strings.CutPrefix(host, "["); ok {
		if ip, ok := strings.CutSuffix(address, "]"); ok {
			if parsed, err := netip.ParseAddr(ip); err == nil && parsed.Is6() {
				host = ip
			}
		}
	}
	return slicesEqualFold(site.Names, host)
}

func (site Site) Validate() error {
	if len(site.SessionKey) < 32 || (!site.NeedsSetup() && (!validUsername(site.Username) || len(site.Salt) != 32 || len(site.PasswordHash) != sha256.Size)) {
		return errors.New("invalid WebUI credentials; run 'sing-man webui passwd' over SSH to reset them")
	}
	return nil
}

func (site Site) PanelBind() (string, error) {
	host, err := bindHost(site.Bind)
	if err != nil {
		return "", err
	}
	_, port, _ := net.SplitHostPort(site.Bind)
	managementPort, _ := strconv.Atoi(port)
	panelPort := site.PanelPort
	if panelPort == 0 {
		panelPort = managementPort + 1
		if managementPort == 65535 {
			panelPort = managementPort - 1
		}
	}
	if panelPort < 1 || panelPort > 65535 || panelPort == managementPort {
		return "", errors.New("panelPort must be a valid port distinct from the WebUI management port")
	}
	return net.JoinHostPort(host, strconv.Itoa(panelPort)), nil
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
	return site.sessionToken(expires, false)
}

func (site Site) sessionToken(expires time.Time, remember bool) string {
	return site.signSession(expires, remember, newSessionID())
}

func newSessionID() string {
	var nonce [16]byte
	rand.Read(nonce[:])
	return base64.RawURLEncoding.EncodeToString(nonce[:])
}

func (site Site) signSession(expires time.Time, remember bool, id string) string {
	payload := strconv.FormatInt(expires.Unix(), 10) + "." + strconv.FormatBool(remember) + "." + id
	mac := hmac.New(sha256.New, site.SessionKey)
	mac.Write([]byte(payload))
	return payload + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (site Site) authorized(r *http.Request) bool {
	expires, _, _ := site.session(r)
	return !expires.IsZero()
}

func (site Site) session(r *http.Request) (time.Time, bool, string) {
	if len(site.SessionKey) < 32 || site.Username == "" {
		return time.Time{}, false, ""
	}
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return time.Time{}, false, ""
	}
	parts := strings.Split(cookie.Value, ".")
	if len(parts) != 4 || len(parts[2]) != 22 || (parts[1] != "true" && parts[1] != "false") {
		return time.Time{}, false, ""
	}
	seconds, err := strconv.ParseInt(parts[0], 10, 64)
	expires := time.Unix(seconds, 0)
	remember, id := parts[1] == "true", parts[2]
	if err != nil || !time.Now().Before(expires) || !hmac.Equal([]byte(cookie.Value), []byte(site.signSession(expires, remember, id))) {
		return time.Time{}, false, ""
	}
	return expires, remember, id
}
