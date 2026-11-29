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
	host, port, err := net.SplitHostPort(bind)
	if err != nil || port == "" || len(password) < 12 || len(password) > 256 {
		return errors.New("provide a bind IP and a password of 12–256 bytes")
	}
	address, err := netip.ParseAddr(host)
	if err != nil || address.IsUnspecified() || address.IsMulticast() {
		return errors.New("bind must name a specific management IP")
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return errors.New("invalid port")
	}
	site := Site{Bind: bind, Names: append([]string{host}, names...), Salt: make([]byte, 32), SessionKey: make([]byte, 32)}
	rand.Read(site.Salt)
	rand.Read(site.SessionKey)
	site.PasswordHash = passwordHash(password, site.Salt)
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
	if _, err := tls.LoadX509KeyPair(certificate, key); err != nil {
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
