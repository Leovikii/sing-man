package change

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestStateRevision(t *testing.T) {
	dir := t.TempDir()
	if Revision(dir) != 0 {
		t.Fatal("missing marker")
	}
	signal(dir, State)
	first := Revision(dir)
	signal(dir, Preferences)
	if first == 0 || Revision(dir) != first {
		t.Fatal("preferences changed the state revision")
	}
	signal(dir, State)
	if Revision(dir) <= first {
		t.Fatal("state did not advance")
	}
	last := Revision(dir)
	path := filepath.Join(dir, State)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	signal(dir, State)
	if Revision(dir) <= last {
		t.Fatal("revision restarted when the marker was recreated")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX); err != nil || Revision(dir) != 0 {
		t.Fatal("read a revision during a write", err)
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_SH); err != nil {
		t.Fatal(err)
	}
	events, err := Watch(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	signal(dir, State)
	select {
	case kind := <-events:
		if kind != "all" {
			t.Fatal(kind)
		}
	case <-time.After(time.Second):
		t.Fatal("missing fallback on contention")
	}
}

func TestBroadcast(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var listeners []<-chan string
	for range 2 {
		events, err := Watch(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		listeners = append(listeners, events)
	}
	signal(dir, "unrelated")
	signal(dir, Preferences)
	signal(dir, State)
	for _, want := range []string{Preferences, State, ""} {
		if want == "" {
			cancel()
		}
		for _, events := range listeners {
			select {
			case got := <-events:
				if got != want {
					t.Fatal(got, want)
				}
			case <-time.After(time.Second):
				t.Fatal("timeout", want)
			}
		}
	}
}
