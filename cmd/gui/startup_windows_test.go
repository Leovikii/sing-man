package main

import (
	"errors"
	"net/http"
	"net/http/httptrace"
	"testing"
	"testing/synctest"
	"time"
)

type probeTransport func(*http.Request) (*http.Response, error)

func (f probeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSmartProbeTiming(t *testing.T) {
	for _, tc := range []struct {
		name, decision string
		elapsed        time.Duration
	}{
		{"no TCP", "", 1500 * time.Millisecond},
		{"failed address", "", 1500 * time.Millisecond},
		{"slow TLS", "standby", 2 * time.Second},
		{"reused", "standby", 2 * time.Second},
		{"stalled TLS", "", 3 * time.Second},
		{"early failure", "", 20 * time.Millisecond},
		{"early baseline", "", 50 * time.Millisecond},
		{"offline", "networkTimeout", 3800 * time.Millisecond},
		{"global budget", "networkTimeout", 4 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				probes := [3]connectionProbe{
					{"https://direct.test", 204, ""},
					{"https://baseline.test", 200, ""},
					{"https://slow.test", 200, ""},
				}
				ended := make(chan struct{}, 2)
				client := &http.Client{Transport: probeTransport(func(r *http.Request) (*http.Response, error) {
					ctx := r.Context()
					switch r.URL.Host {
					case "direct.test":
						trace := httptrace.ContextClientTrace(ctx)
						switch tc.name {
						case "early failure":
							return nil, errors.New("refused")
						case "early baseline":
							time.Sleep(50 * time.Millisecond)
							return nil, errors.New("refused")
						case "failed address":
							trace.ConnectDone("tcp6", "", errors.New("failed"))
						case "reused":
							trace.GotConn(httptrace.GotConnInfo{Reused: true})
						case "slow TLS", "stalled TLS", "global budget":
							trace.ConnectDone("tcp", "", nil)
						}
						if tc.name == "slow TLS" || tc.name == "reused" {
							select {
							case <-time.After(2 * time.Second):
								return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
							case <-ctx.Done():
							}
						}
					case "baseline.test":
						if tc.name != "offline" && tc.name != "global budget" {
							time.Sleep(20 * time.Millisecond)
							return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
						}
					case "slow.test":
						defer func() { ended <- struct{}{} }()
					}
					<-ctx.Done()
					return nil, ctx.Err()
				})}
				start := time.Now()
				got := detectConnection(t.Context(), client, probes)
				if got != tc.decision || time.Since(start) != tc.elapsed {
					t.Fatalf("got %q in %v, want %q in %v", got, time.Since(start), tc.decision, tc.elapsed)
				}
				synctest.Wait()
				if len(ended) == 0 {
					t.Fatal("slow baseline was not canceled")
				}
			})
		})
	}
}
