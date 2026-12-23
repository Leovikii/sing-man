package manager

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"time"
)

var errDownloadCanceled = errors.New("download canceled")

// The updater owns the device lock. Only this job's socket accepts cancellation.
type download struct {
	listener net.Listener
	done     chan struct{}
}

func (job *updateState) listen(cancel context.CancelCauseFunc) error {
	path := filepath.Join(StateDir, "cancel-"+job.ID)
	listener, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	if err := os.Chmod(path, 0600); err != nil {
		listener.Close()
		return err
	}
	d := &download{listener, make(chan struct{})}
	job.download = d
	go func() {
		defer close(d.done)
		if conn, err := listener.Accept(); err == nil {
			cancel(errDownloadCanceled)
			conn.Write([]byte{1})
			conn.Close()
		}
	}()
	return nil
}

func (job *updateState) stopListening() {
	if d := job.download; d != nil {
		d.listener.Close()
		<-d.done
		job.download = nil
	}
}

func (job *updateState) beginInstall(ctx context.Context, target string) error {
	job.stopListening()
	if ctx.Err() != nil || job.ID == "" {
		return ctx.Err()
	}
	job.Progress = 100
	return setUpdate(target, *job)
}

func cancelDownload(ctx context.Context, target, id string) error {
	if !slices.Contains([]string{"core", "app"}, target) || len(id) != 24 {
		return errors.New("invalid download")
	}
	job := readUpdate(target)
	if _, err := hex.DecodeString(id); err != nil || job.ID != id || job.State != "updating" || job.Progress >= 100 {
		return errors.New("download is no longer active")
	}
	dialer := net.Dialer{Timeout: time.Second}
	conn, err := dialer.DialContext(ctx, "unix", filepath.Join(StateDir, "cancel-"+id))
	if err != nil {
		return errors.New("download is no longer active")
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(time.Second))
	var ack [1]byte
	if _, err := io.ReadFull(conn, ack[:]); err != nil || ack[0] != 1 {
		return errors.New("download is no longer active")
	}
	return nil
}
