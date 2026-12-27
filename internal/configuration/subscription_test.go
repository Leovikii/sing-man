package configuration

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSubscriptionUserAgentIncludesRedirect(t *testing.T) {
	const raw = " {\n\"inbounds\": []\n}\n"
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Referer() != "" {
			t.Error("subscription URL leaked on redirect")
		}
		if agent := r.UserAgent(); agent != "sing-box" {
			t.Errorf("%s user agent = %q", r.URL.Path, agent)
		}
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/config", http.StatusFound)
			return
		}
		w.Header().Set("Subscription-Userinfo", "upload=1; download=2; total=10; expire=bad")
		w.Write([]byte(raw))
	}))
	defer fixture.Close()
	got, info, err := downloadSubscription(context.Background(), fixture.URL, "subscription", true, fixture.Client().Transport)
	if info.Used == nil || *info.Used != 3 || info.Total == nil || *info.Total != 10 || info.Expire != nil {
		t.Fatalf("bad metadata %+v", info)
	}
	if err != nil || !bytes.Equal(got, []byte(raw)) {
		t.Fatalf("subscription = %q, %v", got, err)
	}
}
func TestSubscriptionNetworkPolicy(t *testing.T) {
	for _, kind := range []string{"subscription", "nodes"} {
		for _, address := range []string{"127.0.0.1", "[::1]", "192.168.1.1"} {
			if _, _, err := DownloadSubscription(t.Context(), "https://"+address, kind, false); err == nil {
				t.Fatal("accepted private address")
			}
		}
	}
}

func TestSubscriptionSources(t *testing.T) {
	const broken = `{"outbounds":[{"type":"socks","tag":"remote","server":"example.org","server_port":1080,"domain_resolver":"local"}]}`
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != "sing-box" {
			http.Error(w, "wrong client", http.StatusBadRequest)
			return
		}
		w.Header().Set("Subscription-Userinfo", "upload=11;download=29;total=100;expire=1800000000")
		switch r.URL.Path {
		case "/broken":
			w.Write([]byte(broken))
		case "/partial", "/invalid":
			w.Header().Set("Subscription-Userinfo", "upload=bad;download=2;total=bad;expire=0")
			if r.URL.Path == "/partial" {
				w.Header().Set("Subscription-Userinfo", "total=4096")
			}
			w.Write([]byte(broken))
		case "/empty":
			w.Write([]byte(`{"outbounds":[]}`))
		case "/oversized":
			w.Write(bytes.Repeat([]byte("x"), MaxSize+1))
		case "/redirect":
			http.Redirect(w, r, "http://127.0.0.1/secret", http.StatusFound)
		default:
			w.Write([]byte(testLinks))
		}
	}))
	defer fixture.Close()
	desktop := runtime.GOOS == "windows"
	fetch := func(path, source string) ([]byte, SubscriptionInfo, error) {
		return downloadSubscription(t.Context(), fixture.URL+path, source, desktop, fixture.Client().Transport)
	}
	for _, source := range []string{"subscription", "nodes"} {
		for _, path := range []string{"/broken", "/partial", "/invalid"} {
			_, info, err := fetch(path, source)
			if err != nil || (info.NodeCount == 1) != (source == "nodes") ||
				(info.Used != nil) != (path == "/broken") || (info.Expire != nil) != (path == "/broken") ||
				(info.Total != nil) != (path != "/invalid") {
				t.Fatal("incorrect response metadata", source, path, err)
			}
		}
	}
	original, _, err := fetch("/broken", "subscription")
	if err != nil || string(original) != broken {
		t.Fatal("modified full subscription", err)
	}
	nodes, info, err := fetch("/broken", "nodes")
	if err != nil || info.NodeCount != 1 || info.Used == nil || *info.Used != 40 || info.Total == nil || *info.Total != 100 || info.Expire == nil || *info.Expire != 1800000000 || bytes.Contains(nodes, []byte(`"domain_resolver"`)) {
		t.Fatal("bad conversion or headers", err)
	}
	if _, _, err := fetch("/", "subscription"); err == nil {
		t.Fatal("silently changed source")
	}
	for _, path := range []string{"/empty", "/oversized", "/redirect"} {
		if raw, info, err := fetch(path, "nodes"); err == nil || len(raw) != 0 || info != (SubscriptionInfo{}) {
			t.Fatal("failed response retained", path)
		}
	}
	if raw, _, err := downloadSubscription(t.Context(), fixture.URL+"/broken", "nodes", desktop, http.DefaultTransport); err == nil || len(raw) > 0 || strings.Contains(err.Error(), fixture.URL) {
		t.Fatal("accepted untrusted TLS or leaked subscription URL")
	}
	const links = testLinks + `vless://00000000-0000-4000-8000-000000000001@example.org:443?security=tls&type=ws&host=edge.example&path=%2Ftest#web
vmess://00000000-0000-4000-8000-000000000002@example.org:443?security=tls&type=grpc&serviceName=echo#rpc
tuic://00000000-0000-4000-8000-000000000003:pass@example.org:443?congestion_control=bbr#tuic
hy2://password@example.org:443?obfs=salamander&obfs-password=obfs#hy2
anytls://password@example.org:443?sni=edge.example#anytls
socks5://user:pass@example.org:1080#socks
https://user:pass@example.org:443#http
trojan://bad@example.org:443?type=invalid#skip`
	mixed, count, skipped, err := composeNodes([]byte(links), desktop)
	if err != nil || count != 9 || skipped != 1 || !bytes.Contains(mixed, []byte("edge.example")) || !bytes.Contains(mixed, []byte("echo")) {
		t.Fatalf("mixed protocol subscription: %d/%d %v", count, skipped, err)
	}
	if core := os.Getenv("SING_MAN_TEST_CORE"); core != "" {
		dir := t.TempDir()
		for _, tc := range []struct {
			raw   []byte
			valid bool
		}{{original, false}, {nodes, true}, {mixed, true}} {
			file := filepath.Join(dir, "candidate.json")
			candidate, _, _, err := PrepareDashboard(tc.raw)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, candidate, 0600); err != nil {
				t.Fatal(err)
			}
			out, err := exec.CommandContext(t.Context(), core, "check", "-c", file, "-D", dir).CombinedOutput()
			if (err == nil) != tc.valid || !tc.valid && !bytes.Contains(out, []byte("local")) {
				t.Fatalf("core check expected %t: %v %s", tc.valid, err, out)
			}
		}
	}
}

func TestSubscriptionUsage(t *testing.T) {
	for _, header := range []string{"", "upload=7;download=-1;expire=0;total=0", "upload=1;download=9007199254740991;expire=999999999999999;total=invalid"} {
		if userInfo(header) != (SubscriptionInfo{}) {
			t.Fatal("invalid usage", header)
		}
	}
	partial := userInfo("upload=1;total=9")
	if partial.Used != nil || partial.Total == nil || *partial.Total != 9 {
		t.Fatal("partial usage")
	}
}

func TestDialFailureIsNotPolicyRejection(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	if _, err := PublicDialer(nil)(t.Context(), "tcp", addr); !errors.Is(err, ErrAddressScope) {
		t.Fatal(err)
	}
	if _, err := PublicDialer(func(host, port string) bool { return host == "127.0.0.1" })(t.Context(), "tcp", addr); err == nil || errors.Is(err, ErrAddressScope) {
		t.Fatal(err)
	}
}
