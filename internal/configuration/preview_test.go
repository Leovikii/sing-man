package configuration

import (
	"context"
	"strings"
	"testing"
)

func TestDraftPreview(t *testing.T) {
	var cache PreviewCache
	ctx := context.Background()
	view := cache.Preview(ctx, "local", "", `{"id":9007199254740993}`, false)
	if !strings.Contains(view["content"], "\n  \"id\": 9007199254740993") || cache.raw != nil {
		t.Fatal(view)
	}
	if cache.Preview(ctx, "local", "", "{", false)["error"] == "" || cache.Preview(ctx, "nodes", "http://example.com", "", false)["error"] == "" {
		t.Fatal("accepted invalid draft")
	}
}

func TestSaveReviewedSubscription(t *testing.T) {
	var cache PreviewCache
	const url = "https://example.com/sub"
	raw := []byte("{\n \"outbounds\":[] }\n")
	digest := cache.remember(url, "nodes", raw, SubscriptionInfo{NodeCount: 1})
	defer cache.timer.Stop()
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Any attempted download will fail.
	r := ProfileRequest{Kind: "saveProfile", Name: "Test", Source: "nodes", Address: url, Previews: &cache, PreviewDigest: digest}
	change, err := (ProfileIndex{}).Change(ctx, r, false, true, false)
	if err != nil || !change.Validate || string(change.Target.Raw) != string(raw) || change.Target.NodeCount != 1 {
		t.Fatalf("save: %+v %v", change, err)
	}
	for _, test := range []struct{ kind, address, source string }{
		{"update", url, "nodes"}, {"saveProfile", url + "2", "nodes"}, {"saveProfile", url, "subscription"},
	} {
		r.Kind = test.kind
		if _, _, err := r.download(ctx, test.address, test.source, false); err == nil {
			t.Fatalf("unexpected reuse: %+v", test)
		}
	}
}
