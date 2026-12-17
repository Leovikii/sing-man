// Package change broadcasts invalidations through the root-owned runtime directory.
package change

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"

	"golang.org/x/sys/unix"
)

const Dir = "/var/run/sing-man"
const State = "state"
const Preferences = "preferences"

// Missing runtime directories or unavailable inotify fall back to periodic reads.
func Notify(kind string) {
	signal(Dir, kind)
}

func signal(dir, kind string) {
	fd, err := unix.Open(dir+"/"+kind, unix.O_CREAT|unix.O_RDWR|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err == nil {
		defer unix.Close(fd) // IN_CLOSE_WRITE publishes the completed change.
	}
	if kind == State && (err != nil || !advance(fd)) {
		signal(dir, "all")
	}
}

// CLI, worker and background jobs can finish concurrently. Lock only the counter.
func advance(fd int) bool {
	if unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB) != nil {
		return false
	}
	var data [8]byte
	n, err := unix.Pread(fd, data[:], 0)
	if err != nil || n != 0 && n != len(data) {
		return false
	}
	// The unprivileged WebUI can traverse the protected directory but runs under a different UID.
	if n == 0 && unix.Fchmod(fd, 0644) != nil {
		return false
	}
	// Recreating the marker during a session must not restart the sequence at one.
	var now unix.Timespec
	if unix.ClockGettime(unix.CLOCK_BOOTTIME, &now) != nil {
		return false
	}
	revision := max(binary.LittleEndian.Uint64(data[:])+1, uint64(now.Nano()/1000))
	binary.LittleEndian.PutUint64(data[:], revision)
	n, err = unix.Pwrite(fd, data[:], 0)
	return err == nil && n == len(data)
}

// Revision returns zero when a notification cannot safely be deduplicated.
func Revision(dir string) uint64 {
	fd, err := unix.Open(dir+"/"+State, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return 0
	}
	defer unix.Close(fd)
	// Pair with advance's exclusive lock. Contention disables deduplication.
	if unix.Flock(fd, unix.LOCK_SH|unix.LOCK_NB) != nil {
		return 0
	}
	var data [8]byte
	if n, err := unix.Read(fd, data[:]); err != nil || n != len(data) {
		return 0
	}
	revision := binary.LittleEndian.Uint64(data[:])
	if revision >= 1<<53 {
		return 0
	}
	return revision
}

func Watch(ctx context.Context, dir string) (<-chan string, error) {
	fd, err := unix.InotifyInit1(unix.IN_NONBLOCK | unix.IN_CLOEXEC)
	if err != nil {
		return nil, err
	}
	if _, err = unix.InotifyAddWatch(fd, dir, unix.IN_CLOSE_WRITE|unix.IN_ONLYDIR|unix.IN_DONT_FOLLOW); err != nil {
		unix.Close(fd)
		return nil, err
	}
	file := os.NewFile(uintptr(fd), "changes")
	events := make(chan string, 2)
	go func() {
		defer close(events)
		defer file.Close()
		stop := context.AfterFunc(ctx, func() { file.Close() })
		defer stop()
		var buf [4096]byte
		for {
			n, err := file.Read(buf[:])
			if err != nil {
				return
			}
			for data := buf[:n]; len(data) >= unix.SizeofInotifyEvent; {
				mask := binary.NativeEndian.Uint32(data[4:])
				end := unix.SizeofInotifyEvent + int(binary.NativeEndian.Uint32(data[12:]))
				name := string(bytes.TrimRight(data[unix.SizeofInotifyEvent:end], "\x00"))
				data = data[end:]
				if mask&unix.IN_IGNORED != 0 {
					return
				}
				if mask&unix.IN_Q_OVERFLOW != 0 {
					name = "all"
				}
				if name != State && name != Preferences && name != "all" {
					continue
				}
				select {
				case events <- name:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return events, nil
}
