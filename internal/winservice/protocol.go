// Package winservice defines the Windows GUI and service boundary.
package winservice

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/Leovikii/sing-man/internal/dashboard"
)

const (
	Name     = "sing-man-service"
	Pipe     = `\\.\pipe\sing-man-service`
	Protocol = 3
	maxFrame = 8 << 20
)

type Operation string

// StartupFailurePrefix identifies a public kernel diagnostic in LastError.
const StartupFailurePrefix = "sing-box startup failed: "

const (
	Handshake       Operation = "handshake"
	ResetWorkDir    Operation = "resetWorkDir"
	Status          Operation = "status"
	Check           Operation = "check"
	Start           Operation = "start"
	Stop            Operation = "stop"
	Restart         Operation = "restart"
	VerifyListener  Operation = "verifyListener"
	SyncProxyBackup Operation = "syncProxyBackup"
	SetAutoPause    Operation = "setAutoPause"
	InstallCore     Operation = "installCore"
	RemoveCore      Operation = "removeCore"
	Shutdown        Operation = "shutdown"
)

type ProxyBackup struct {
	Owned   string  `json:"owned"`
	Server  *string `json:"server"`
	Enabled *uint32 `json:"enabled"`
}

type Request struct {
	Operation  Operation       `json:"operation"`
	Protocol   int             `json:"protocol,omitempty"`
	Config     json.RawMessage `json:"config,omitempty"`
	Listener   string          `json:"listener,omitempty"`
	Proxy      *ProxyBackup    `json:"proxy,omitempty"`
	Version    string          `json:"version,omitempty"`
	Accelerate bool            `json:"accelerate,omitempty"`
	Preview    bool            `json:"preview,omitempty"`
	Mode       string          `json:"mode,omitempty"`
	AutoPause  bool            `json:"autoPause,omitempty"`
}

type Snapshot struct {
	Version           string                             `json:"version,omitempty"`
	PID               uint32                             `json:"pid,omitempty"`
	Created           int64                              `json:"created,omitempty"`
	Mode              string                             `json:"mode,omitempty"`
	PauseToken        string                             `json:"pauseToken,omitempty"`
	LastError         string                             `json:"lastError,omitempty"`
	Dashboard         map[string]dashboard.DownloadState `json:"dashboard,omitempty"`
	DashboardRevision uint64                             `json:"dashboardRevision,omitempty"`
}

type Response struct {
	UploadSize int64    `json:"uploadSize,omitempty"`
	Error      string   `json:"error,omitempty"`
	Status     Snapshot `json:"status"`
	Owned      bool     `json:"owned,omitempty"`
	Event      string   `json:"event,omitempty"`
}

// ConfirmsStopped distinguishes a service snapshot from an unanswered call.
func (r Response) ConfirmsStopped(err error) bool {
	return r.Status.PID == 0 && (err == nil || r.Error != "")
}

// A package install follows its request frame with the official archive bytes.
// The service reads the length from its own release metadata.
func ReadFrame(reader io.Reader, value any) error {
	var size uint32
	if err := binary.Read(reader, binary.LittleEndian, &size); err != nil {
		return err
	}
	if size == 0 || size > maxFrame {
		return errors.New("invalid service IPC frame length")
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(reader, data); err != nil {
		return err
	}
	if err := json.Unmarshal(data, value); err != nil {
		return fmt.Errorf("invalid service IPC message: %w", err)
	}
	return nil
}

func WriteFrame(writer io.Writer, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(data) > maxFrame {
		return errors.New("service IPC message is too large")
	}
	if err := binary.Write(writer, binary.LittleEndian, uint32(len(data))); err != nil {
		return err
	}
	n, err := writer.Write(data)
	if err == nil && n != len(data) {
		return io.ErrShortWrite
	}
	return err
}

// A Windows message-mode pipe can cancel an event without leaving its length
// header in the stream. Submit the full frame in one write.
func writeEventFrame(writer io.Writer, response Response) (int, int, error) {
	data, err := json.Marshal(response)
	if err != nil {
		return 0, 0, err
	}
	frame := make([]byte, 4, 4+len(data))
	binary.LittleEndian.PutUint32(frame, uint32(len(data)))
	frame = append(frame, data...)
	n, err := writer.Write(frame)
	return n, len(frame), err
}
