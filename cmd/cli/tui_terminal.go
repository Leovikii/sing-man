package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Leovikii/sing-man/internal/change"
	"golang.org/x/sys/unix"
)

const (
	tuiEnter     = "\x1b[?1049h\x1b[?25l\x1b[?1000h\x1b[?1006h\x1b[?2004h"
	tuiLeave     = "\x1b[0m\x1b[?2004l\x1b[?1006l\x1b[?1000l\x1b[?25h\x1b[?1049l"
	pasteEnd     = "\x1b[201~"
	maxTUIInput  = 16 << 10
	pasteTimeout = 1500 * time.Millisecond
)

func interactiveTerminal(in, out *os.File, term string) bool {
	if strings.EqualFold(term, "dumb") {
		return false
	}
	_, inputErr := unix.IoctlGetTermios(int(in.Fd()), unix.TCGETS)
	_, outputErr := unix.IoctlGetTermios(int(out.Fd()), unix.TCGETS)
	return inputErr == nil && outputErr == nil
}

func interactive() error {
	if os.Geteuid() != 0 {
		return errors.New("run 'sing-man' as root, or use 'sing-man -h' to view commands")
	}
	if !initialized() {
		if err := initialize(nil); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(stop)
	go func() {
		select {
		case <-stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	resize := make(chan os.Signal, 1)
	signal.Notify(resize, syscall.SIGWINCH)
	defer signal.Stop(resize)
	fd := int(os.Stdin.Fd())
	original, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return err
	}
	raw := *original
	raw.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON
	raw.Oflag &^= unix.OPOST
	raw.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	raw.Cflag &^= unix.CSIZE | unix.PARENB
	raw.Cflag |= unix.CS8
	raw.Cc[unix.VMIN], raw.Cc[unix.VTIME] = 1, 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &raw); err != nil {
		return err
	}
	defer func() {
		_, _ = io.WriteString(os.Stdout, tuiLeave)
		_ = unix.IoctlSetTermios(fd, unix.TCSETS, original)
	}()
	if _, err := io.WriteString(os.Stdout, tuiEnter); err != nil {
		return err
	}
	return runTUI(ctx, fd, os.Stdout, resize)
}

type tuiInput struct {
	key, text string
	x, y      int
}

type tuiDecoder struct {
	buffer        []byte
	paste         bool
	pasteTooLong  bool
	payload       []byte
	controlString bool
	controlBytes  int
}

func (d *tuiDecoder) next(escapeExpired bool) (tuiInput, bool) {
	for len(d.buffer) != 0 {
		if d.controlString {
			for index, value := range d.buffer {
				if value == 3 {
					*d = tuiDecoder{}
					return tuiInput{key: "interrupt"}, true
				}
				if value == '\a' {
					d.buffer, d.controlString = d.buffer[index+1:], false
					break
				}
				if value == 27 && index+1 < len(d.buffer) && d.buffer[index+1] == '\\' {
					d.buffer, d.controlString = d.buffer[index+2:], false
					break
				}
				if value == 27 && index+1 == len(d.buffer) {
					break
				}
				d.controlBytes++
				if d.controlBytes >= maxTUIInput {
					// Drop the rest of this input chunk so its payload cannot become shortcuts.
					*d = tuiDecoder{}
					return tuiInput{}, false
				}
			}
			if d.controlString {
				// Keep only a possible split ST byte, regardless of the string length.
				if d.buffer[len(d.buffer)-1] == 27 {
					d.buffer = d.buffer[len(d.buffer)-1:]
				} else {
					d.buffer = nil
				}
				return tuiInput{}, false
			}
			continue
		}
		if d.paste {
			end := bytes.Index(d.buffer, []byte(pasteEnd))
			if interrupt := bytes.IndexByte(d.buffer, 3); interrupt >= 0 && (end < 0 || interrupt < end) {
				*d = tuiDecoder{}
				return tuiInput{key: "interrupt"}, true
			}
			if end < 0 {
				keep := min(len(d.buffer), len(pasteEnd)-1)
				n := len(d.buffer) - keep
				d.appendPaste(d.buffer[:n])
				d.buffer = d.buffer[n:]
				return tuiInput{}, false
			}
			d.appendPaste(d.buffer[:end])
			d.buffer = d.buffer[end+len(pasteEnd):]
			text, tooLong := string(d.payload), d.pasteTooLong
			d.payload, d.paste, d.pasteTooLong = nil, false, false
			if !tooLong {
				return tuiInput{key: "paste", text: text}, true
			}
			return tuiInput{key: "pasteCancelled"}, true
		}
		first := d.buffer[0]
		if first != 27 {
			if !utf8.FullRune(d.buffer) {
				return tuiInput{}, false
			}
			r, n := utf8.DecodeRune(d.buffer)
			d.buffer = d.buffer[n:]
			switch r {
			case 3:
				return tuiInput{key: "interrupt"}, true
			case 4:
				return tuiInput{key: "eof"}, true
			case '\r', '\n':
				return tuiInput{key: "enter"}, true
			case '\t':
				return tuiInput{key: "tab"}, true
			case 8, 127:
				return tuiInput{key: "backspace"}, true
			default:
				if !unicode.IsControl(r) {
					return tuiInput{key: "text", text: string(r)}, true
				}
			}
			continue
		}
		if len(d.buffer) == 1 {
			if !escapeExpired {
				return tuiInput{}, false
			}
			d.buffer = d.buffer[1:]
			return tuiInput{key: "escape"}, true
		}
		switch d.buffer[1] {
		case 3:
			d.buffer = d.buffer[2:]
			return tuiInput{key: "interrupt"}, true
		case ']', 'P', '_', '^', 'X':
			d.buffer, d.controlString = d.buffer[2:], true
			d.controlBytes = 0
			continue
		case '[', 'O':
		default:
			if !utf8.FullRune(d.buffer[1:]) && !escapeExpired {
				return tuiInput{}, false
			}
			_, n := utf8.DecodeRune(d.buffer[1:])
			d.buffer = d.buffer[1+n:]
			continue
		}
		end := 2
		for end < len(d.buffer) && d.buffer[end] >= 0x20 && d.buffer[end] <= 0x3f {
			end++
		}
		if end == len(d.buffer) {
			if !escapeExpired && end < 64 {
				return tuiInput{}, false
			}
			d.buffer = nil
			continue
		}
		if d.buffer[end] < 0x40 || d.buffer[end] > 0x7e {
			d.buffer = d.buffer[end:]
			continue
		}
		parameters, final := string(d.buffer[2:end]), d.buffer[end]
		d.buffer = d.buffer[end+1:]
		if final == '~' && parameters == "200" {
			d.paste = true
			continue
		}
		if parameters == "" {
			if key := tuiFinalKey[final]; key != "" {
				return tuiInput{key: key}, true
			}
		} else if final == '~' {
			if key := tuiNumberKey[parameters]; key != "" {
				return tuiInput{key: key}, true
			}
		} else if final == 'M' && strings.HasPrefix(parameters, "<") {
			if event, ok := tuiMouse(parameters[1:]); ok {
				return event, true
			}
		}
	}
	return tuiInput{}, false
}

var tuiFinalKey = map[byte]string{
	'A': "up", 'B': "down", 'C': "right", 'D': "left", 'H': "home", 'F': "end", 'Z': "backtab",
}

var tuiNumberKey = map[string]string{
	"1": "home", "3": "delete", "4": "end", "5": "pageup", "6": "pagedown", "7": "home", "8": "end",
}

func (d *tuiDecoder) appendPaste(data []byte) {
	if d.pasteTooLong || len(data) > maxTUIInput-len(d.payload) {
		d.payload, d.pasteTooLong = nil, true
		return
	}
	d.payload = append(d.payload, data...)
}

func tuiMouse(data string) (tuiInput, bool) {
	parts := strings.Split(data, ";")
	if len(parts) != 3 {
		return tuiInput{}, false
	}
	button, err := strconv.Atoi(parts[0])
	x, xerr := strconv.Atoi(parts[1])
	y, yerr := strconv.Atoi(parts[2])
	if err != nil || xerr != nil || yerr != nil || x < 1 || y < 1 || button < 0 {
		return tuiInput{}, false
	}
	var key string
	switch button &^ (4 | 8 | 16) {
	case 0:
		key = "mouse"
	case 64:
		key = "wheelup"
	case 65:
		key = "wheeldown"
	default:
		return tuiInput{}, false
	}
	return tuiInput{key: key, x: x, y: y}, true
}

func runTUI(ctx context.Context, fd int, out *os.File, resize <-chan os.Signal) error {
	screen := newTUI(ctx)
	defer screen.cancel()
	if os.MkdirAll(change.Dir, 0750) == nil {
		screen.events, _ = change.Watch(screen.ctx, change.Dir)
	}
	previousLogs := log.Writer()
	log.SetOutput(screen.logs)
	defer log.SetOutput(previousLogs)
	decoder := tuiDecoder{}
	poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	var pendingSince time.Time
	var input [4096]byte
	screen.refresh()
	for !screen.quit && ctx.Err() == nil {
		if screen.collect() {
			screen.dirty = true
		}
		if screen.quit || ctx.Err() != nil {
			break
		}
		select {
		case <-resize:
			screen.lastFrame = ""
			screen.dirty = true
		default:
		}
		if s, now := screen, time.Now(); s.busy && s.spinnerX != 0 && !now.Before(s.nextSpinner) {
			s.nextSpinner = now.Add(tuiSpinnerInterval)
			s.spinnerFrame = (s.spinnerFrame + 1) % len(tuiSpinner)
			if !s.dirty {
				if _, err := fmt.Fprintf(out, "\x1b7\x1b[%d;%dH%s%c%s\x1b8",
					s.spinnerY, s.spinnerX, s.color(tuiAccent), tuiSpinner[s.spinnerFrame], tuiReset); err != nil {
					return err
				}
			}
		}
		if screen.dirty {
			size, err := unix.IoctlGetWinsize(int(out.Fd()), unix.TIOCGWINSZ)
			if err != nil {
				return err
			}
			width, height := int(size.Col), int(size.Row)
			if width == 0 || height == 0 {
				width, height = 80, 24
			}
			if err := screen.draw(out, width, height); err != nil {
				return err
			}
			screen.dirty = false
		}
		wait := 250
		if screen.readPending || len(decoder.buffer) != 0 && !decoder.paste && !decoder.controlString {
			wait = 50
		}
		if screen.busy && screen.spinnerX != 0 {
			wait = min(wait, max(1, int(time.Until(screen.nextSpinner)/time.Millisecond)))
		}
		n, err := unix.Poll(poll, wait)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return err
		}
		if n != 0 && poll[0].Revents&unix.POLLIN != 0 {
			count, err := unix.Read(fd, input[:])
			if errors.Is(err, unix.EINTR) {
				continue
			}
			if err != nil {
				return fmt.Errorf("read terminal: %w", err)
			}
			if count == 0 {
				break
			}
			decoder.buffer = append(decoder.buffer, input[:count]...)
			pendingSince = time.Now()
		} else if n != 0 && poll[0].Revents&(unix.POLLHUP|unix.POLLERR|unix.POLLNVAL) != 0 {
			break
		}
		for !screen.quit {
			elapsed := time.Since(pendingSince)
			if elapsed >= pasteTimeout && (decoder.paste || decoder.controlString) {
				if decoder.paste {
					screen.handle(tuiInput{key: "pasteCancelled"})
				}
				decoder = tuiDecoder{}
			}
			event, ok := decoder.next(elapsed >= 50*time.Millisecond)
			if !ok {
				break
			}
			screen.handle(event)
		}
	}
	return nil
}
