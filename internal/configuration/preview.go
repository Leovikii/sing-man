package configuration

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

// Keep at most one remote response in memory. A cache miss must still
// produce the exact bytes the user reviewed before a save can proceed.
type PreviewCache struct {
	mu                      sync.Mutex
	timer                   *time.Timer
	address, source, digest string
	raw                     []byte
	info                    SubscriptionInfo
}

func (c *PreviewCache) Preview(ctx context.Context, source, address, content string, desktop bool) map[string]string {
	raw := []byte(content)
	if source == "local" {
		if !ValidProfileContent(raw) {
			return map[string]string{"error": "Invalid configuration"}
		}
		return ProfileView(raw, true)
	}
	url, err := SubscriptionURL(strings.TrimSpace(address))
	if err != nil {
		return map[string]string{"error": "Enter an HTTPS address"}
	}
	raw, info, err := DownloadSubscription(ctx, url.String(), source, desktop)
	if err != nil {
		message := "Could not download configuration"
		var problem Problem
		if errors.As(err, &problem) {
			switch problem.Code {
			case "noNodes":
				message = "No usable nodes"
			case "invalid":
				message = "Invalid configuration"
			}
		}
		return map[string]string{"error": message}
	}
	view := ProfileView(raw, true)
	if view == nil {
		return map[string]string{"error": "Invalid configuration"}
	}
	view["digest"] = c.remember(url.String(), source, raw, info)
	return view
}

func (c *PreviewCache) remember(address, source string, raw []byte, info SubscriptionInfo) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.timer != nil {
		c.timer.Stop()
	}
	c.address, c.source, c.digest, c.raw, c.info = address, source, Digest(raw), raw, info
	var timer *time.Timer
	timer = time.AfterFunc(5*time.Minute, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.timer == timer {
			c.address, c.source, c.digest, c.raw, c.info, c.timer = "", "", "", nil, SubscriptionInfo{}, nil
		}
	})
	c.timer = timer
	return c.digest
}

func (r ProfileRequest) download(ctx context.Context, address, source string, desktop bool) ([]byte, SubscriptionInfo, error) {
	if r.Kind != "saveProfile" {
		return DownloadSubscription(ctx, address, source, desktop)
	}
	if c := r.Previews; c != nil && r.PreviewDigest != "" {
		c.mu.Lock()
		if c.address == address && c.source == source && c.digest == r.PreviewDigest {
			raw, info := c.raw, c.info
			c.mu.Unlock()
			return raw, info, nil
		}
		c.mu.Unlock()
	}
	raw, info, err := DownloadSubscription(ctx, address, source, desktop)
	if err == nil && r.PreviewDigest != "" && Digest(raw) != r.PreviewDigest {
		return nil, SubscriptionInfo{}, Problem{Code: "previewChanged", Detail: "preview changed"}
	}
	return raw, info, err
}
