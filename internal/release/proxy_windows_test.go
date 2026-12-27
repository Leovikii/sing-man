package release

import "testing"

func TestManualProxy(t *testing.T) {
	for _, s := range []string{"127.0.0.1:7890", "http=a;https=127.0.0.1:7890"} {
		p, err := manualProxy(s, "<local>", "api.github.com")
		if err != nil || p.String() != "http://127.0.0.1:7890" {
			t.Fatal(p, err)
		}
		if p, err := manualProxy(s, "*.github.com", "api.github.com"); err != nil || p != nil {
			t.Fatal(p, err)
		}
	}
	if _, err := manualProxy("http://a:b@proxy", "", "github.com"); err == nil {
		t.Fatal("accepted embedded credentials")
	}
}
