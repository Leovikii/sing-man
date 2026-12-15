package main

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestRetryWatchers(t *testing.T) {
	for _, fails := range [][2]int{{1, 0}, {0, 1}, {1, 2}, {9, 9}} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			var calls, closed [2]int
			watcher := func(i int) func(chan struct{}) (func(), error) {
				return func(chan struct{}) (func(), error) {
					calls[i]++
					if calls[i] <= fails[i] {
						return nil, errors.New("injected")
					}
					return func() { closed[i]++ }, nil
				}
			}
			attempts := 0
			time.AfterFunc(time.Minute, cancel)
			followDefaultRoutes(ctx, time.Millisecond, func() (map[defaultRoute]struct{}, error) { return map[defaultRoute]struct{}{{}: {}}, nil }, watcher(0), watcher(1), nil, false, func(bool, func() bool) bool { attempts++; return false })
			for i, f := range fails {
				wantClosed := 1
				if f >= 5 {
					wantClosed = 0
				}
				if calls[i] != min(5, f+1) || closed[i] != wantClosed {
					t.Fatalf("%v calls %v closes %v", fails, calls, closed)
				}
			}
			want := 1
			if fails[0] != 9 {
				want += max(fails[0], fails[1])
			}
			if attempts != want {
				t.Fatal(attempts)
			}
		})
	}
}

func TestTrayNoticeAcknowledgement(t *testing.T) {
	b, err := newBackend(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer b.cancel()
	b.traySequence, b.trayError = 2, "failed"
	for _, id := range []uint64{0, 1, 2} {
		b.AcknowledgeTrayNotice(id)
		if (b.Snapshot()["trayNotice"] != nil) != (id != 2) {
			t.Fatal(id)
		}
	}
}

func TestConfirmResolvedUpdate(t *testing.T) {
	for _, target := range []string{"app", "core"} {
		cmd := Command{Kind: "installUpdate", Target: target, ExpectedVersion: "1.2.0"}
		if cmd.confirmedUpdate("1.3.0", true) || !cmd.confirmedUpdate("1.2.0", false) {
			t.Fatal(target)
		}
		cmd.ExpectedVersion = ""
		if cmd.confirmedUpdate("1.3.0", false) || cmd.confirmedUpdate("1.3.0", true) != (target == "core") {
			t.Fatal(target)
		}
		cmd.Kind = "checkUpdate"
		if cmd.confirmedUpdate("1.3.0", true) {
			t.Fatal(target)
		}
	}
}
