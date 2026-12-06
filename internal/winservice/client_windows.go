package winservice

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"sync"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

var ErrUnavailable = errors.New("Sing Man kernel service is unavailable. Run the installer to repair it")

type Client struct {
	conn      net.Conn
	mu        sync.Mutex
	responses chan Response
	events    chan string
	done      chan struct{}
	eventMu   sync.Mutex
	pending   []string
	eventWake chan struct{}
}

func Available() error {
	service, err := openService(windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return service.Close()
}

func Connect(ctx context.Context) (*Client, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	service, err := openService(windows.SERVICE_QUERY_STATUS | windows.SERVICE_START)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer service.Close()
	for {
		pid, err := startService(ctx, service.Query, func() error { return service.Start() })
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
		conn, err := dial(ctx, pid)
		if err == nil {
			client := &Client{
				conn: conn, responses: make(chan Response, 1), events: make(chan string),
				done: make(chan struct{}), eventWake: make(chan struct{}, 1),
			}
			go client.deliverEvents()
			go client.read()
			if _, err = client.Call(ctx, Request{Operation: Handshake, Protocol: Protocol}); err == nil {
				return client, nil
			}
			client.Close()
		}
		if !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) && !errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED) &&
			!errors.Is(err, windows.ERROR_BROKEN_PIPE) && !errors.Is(err, windows.ERROR_NO_DATA) &&
			!errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("%w: %w", ErrUnavailable, ctx.Err())
		case <-time.After(75 * time.Millisecond):
		}
	}
}

func startService(ctx context.Context, query func() (svc.Status, error), start func() error) (uint32, error) {
	for {
		status, err := query()
		if err != nil {
			return 0, err
		}
		if status.State == svc.Running && status.ProcessId != 0 {
			return status.ProcessId, nil
		}
		if status.State == svc.Stopped {
			if err := start(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
				return 0, err
			}
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(75 * time.Millisecond):
		}
	}
}

func (c *Client) read() {
	defer close(c.done)
	defer c.conn.Close()
	for {
		var response Response
		if err := ReadFrame(c.conn, &response); err != nil {
			return
		}
		if response.Event != "" {
			c.queueEvent(response.Event)
			continue
		}
		select {
		case c.responses <- response:
		default:
			return
		}
	}
}

func (c *Client) queueEvent(event string) {
	switch event {
	case "logs", "coreExited", "suspend", "resume":
	default:
		return
	}
	c.eventMu.Lock()
	if !slices.Contains(c.pending, event) {
		c.pending = append(c.pending, event)
	}
	c.eventMu.Unlock()
	select {
	case c.eventWake <- struct{}{}:
	default:
	}
}

func (c *Client) deliverEvents() {
	defer close(c.events)
	for {
		select {
		case <-c.done:
			return
		case <-c.eventWake:
		}
		for {
			c.eventMu.Lock()
			if len(c.pending) == 0 {
				c.eventMu.Unlock()
				break
			}
			event := c.pending[0]
			c.pending = slices.Delete(c.pending, 0, 1)
			c.eventMu.Unlock()
			select {
			case <-c.done:
				return
			case c.events <- event:
			}
		}
	}
}

func (c *Client) Close() error { return c.conn.Close() }

func (c *Client) Done() <-chan struct{} { return c.done }

func (c *Client) Events() <-chan string { return c.events }

func (c *Client) Call(ctx context.Context, request Request) (Response, error) {
	return c.call(ctx, request, nil, 0)
}

func (c *Client) Upload(ctx context.Context, request Request, body io.Reader, size int64) (Response, error) {
	return c.call(ctx, request, body, size)
}

func (c *Client) call(ctx context.Context, request Request, body io.Reader, size int64) (Response, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	closed := make(chan struct{})
	cancelled := context.AfterFunc(ctx, func() {
		c.Close()
		close(closed)
	})
	defer func() {
		if !cancelled() {
			<-closed
		}
	}()
	if err := WriteFrame(c.conn, request); err != nil {
		c.Close()
		return Response{}, err
	}
	response, err := c.receive(ctx)
	if err != nil || body == nil {
		return response, err
	}
	if response.UploadSize != size || size <= 0 {
		c.Close()
		return response, errors.New("download contradicts the official package size")
	}
	if _, err := io.CopyN(c.conn, body, size); err != nil {
		c.Close()
		return Response{}, err
	}
	return c.receive(ctx)
}

func (c *Client) receive(ctx context.Context) (Response, error) {
	select {
	case response := <-c.responses:
		if response.Error != "" {
			return response, errors.New(response.Error)
		}
		return response, nil
	case <-c.done:
		select {
		case response := <-c.responses:
			if response.Error != "" {
				return response, errors.New(response.Error)
			}
			return response, nil
		default:
			return Response{}, io.ErrUnexpectedEOF
		}
	case <-ctx.Done():
		c.Close()
		return Response{}, ctx.Err()
	}
}
