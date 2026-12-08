package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/Leovikii/sing-man/internal/winservice"
)

type connectionProbe struct {
	url    string
	status int
	body   string
}

func smartConnection(ctx context.Context) string {
	if winservice.HasCaptivePortal() {
		return "networkUnverified"
	}
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 1500 * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	probes := [3]connectionProbe{
		{"https://clients3.google.com/generate_204", http.StatusNoContent, ""},
		{"http://www.msftconnecttest.com/connecttest.txt", http.StatusOK, "Microsoft Connect Test"},
		{"https://www.apple.com/library/test/success.html", http.StatusOK, "<body>success</body>"},
	}
	return detectConnection(ctx, client, probes)
}

func detectConnection(parent context.Context, client *http.Client, probes [3]connectionProbe) string {
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	for attempt := 0; attempt < 2; attempt++ {
		decision := connectionRound(ctx, client, probes)
		if decision == "" || decision == "standby" || attempt == 1 {
			return decision
		}
		select {
		case <-ctx.Done():
			return "networkTimeout"
		case <-time.After(800 * time.Millisecond):
		}
	}
	return "networkUnverified"
}

func connectionRound(ctx context.Context, client *http.Client, probes [3]connectionProbe) string {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		index                         int
		verified, timeout, unexpected bool
	}
	results := make(chan result, len(probes))
	for index, probe := range probes {
		go func() {
			verified, timeout, unexpected := probe.check(ctx, client)
			results <- result{index, verified, timeout, unexpected}
		}()
	}
	var baseline, timeout, unexpected bool
	for range probes {
		select {
		case <-ctx.Done():
			return "networkTimeout"
		case result := <-results:
			if result.index == 0 && result.verified {
				return "standby"
			}
			baseline = baseline || result.verified
			timeout = timeout || result.timeout
			unexpected = unexpected || result.unexpected
		}
	}
	if baseline {
		return ""
	}
	if timeout && !unexpected {
		return "networkTimeout"
	}
	return "networkUnverified"
}

func (probe connectionProbe) check(ctx context.Context, client *http.Client) (verified, timeout, unexpected bool) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, probe.url, nil)
	if err != nil {
		return false, false, false
	}
	response, err := client.Do(request)
	if err != nil {
		var failure net.Error
		return false, errors.As(err, &failure) && failure.Timeout(), false
	}
	defer response.Body.Close()
	if response.StatusCode != probe.status {
		return false, false, true
	}
	if probe.body == "" {
		return true, false, false
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 4097))
	if err != nil {
		var failure net.Error
		return false, errors.As(err, &failure) && failure.Timeout(), false
	}
	if len(data) > 4096 {
		return false, false, true
	}
	text := strings.TrimSpace(string(data))
	verified = text == probe.body || probe.body == "<body>success</body>" && strings.Contains(strings.ToLower(text), probe.body)
	return verified, false, !verified
}
