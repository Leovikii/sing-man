package server

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWorkerPeer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "worker")
	if _, err := WorkerListener(path, -1, os.Getgid()); err == nil {
		t.Fatal("negative uid")
	}
	l, err := WorkerListener(path, os.Getuid(), os.Getgid())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := l.(workerListener).SetDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	dial := func() {
		c, e := net.Dial("unix", path)
		if e != nil {
			t.Fatal(e)
		}
		c.Close()
	}
	dial()
	c, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if os.Getuid() != 0 {
		bad := l.(workerListener)
		bad.uid++
		dial()
		if c, e := bad.Accept(); e == nil {
			c.Close()
			t.Fatal("wrong peer admitted")
		}
	}
}
