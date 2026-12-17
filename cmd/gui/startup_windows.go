package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"time"

	"github.com/Leovikii/sing-man/internal/winservice"
)

const (
	connectBudget = 1500 * time.Millisecond
	directBudget  = 3 * time.Second
)

type connectionProbe struct {
	url    string
	status int
	body   string
}

func smartConnection(ctx context.Context, current func() bool) string {
	// Transport may finish a dial after the originating request is canceled.
	dialer := &net.Dialer{Timeout: connectBudget}
	transport := &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: directBudget}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	probes := [3]connectionProbe{
		{"https://www.google.com/generate_204", http.StatusNoContent, ""},
		{"http://www.msftconnecttest.com/connecttest.txt", http.StatusOK, "Microsoft Connect Test"},
		{"https://www.apple.com/library/test/success.html", http.StatusOK, "<body>success</body>"},
	}
	return retrySmartProbe(ctx, 3*time.Second, current, winservice.HasCaptivePortal, func() string { return detectConnection(ctx, client, probes) })
}

// DNS and upstream connectivity can settle after the last route notification.
func retrySmartProbe(ctx context.Context, delay time.Duration, current, portal func() bool, probe func() string) string {
	if portal() {
		return "networkUnverified"
	}
	decision := probe()
	if decision != "networkUnverified" && decision != "networkTimeout" || !current() {
		return decision
	}
	select {
	case <-ctx.Done():
		return decision
	case <-time.After(delay):
	}
	if !current() || portal() {
		return "networkUnverified"
	}
	return probe()
}

// GotConn alone is too late for HTTPS: the TLS handshake can still be in progress.
func probeContext(parent context.Context, direct bool) (context.Context, context.CancelFunc) {
	if !direct {
		return context.WithTimeout(parent, connectBudget)
	}
	limit, stop := context.WithTimeout(parent, directBudget)
	ctx, cancel := context.WithCancelCause(limit)
	timer := time.AfterFunc(connectBudget, func() { cancel(context.DeadlineExceeded) })
	trace := &httptrace.ClientTrace{
		ConnectDone: func(network, _ string, err error) {
			if err == nil && strings.HasPrefix(network, "tcp") {
				timer.Stop()
			}
		},
		GotConn: func(httptrace.GotConnInfo) { timer.Stop() },
	}
	return httptrace.WithClientTrace(ctx, trace), func() {
		timer.Stop()
		cancel(nil)
		stop()
	}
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
			request, stop := probeContext(ctx, index == 0)
			defer stop()
			verified, timeout, unexpected := probe.check(request, client)
			timeout = timeout || errors.Is(context.Cause(request), context.DeadlineExceeded)
			results <- result{index, verified, timeout, unexpected}
		}()
	}
	var directFailed, baseline, timeout, unexpected bool
	for range probes {
		select {
		case <-ctx.Done():
			return "networkTimeout"
		case result := <-results:
			if ctx.Err() != nil {
				return "networkTimeout"
			}
			if result.index == 0 {
				if result.verified {
					return "standby"
				}
				directFailed = true
			} else if result.verified {
				baseline = true
			}
			if directFailed && baseline {
				return ""
			}
			timeout = timeout || result.timeout
			unexpected = unexpected || result.unexpected
		}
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
