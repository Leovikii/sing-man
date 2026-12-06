// Package winservice defines the Windows GUI and service boundary.
package winservice

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const (
	Name     = "sing-man-service"
	Pipe     = `\\.\pipe\sing-man-service`
	Protocol = 1
	maxFrame = 8 << 20
)

type Operation string

const (
	Handshake       Operation = "handshake"
	Status          Operation = "status"
	Check           Operation = "check"
	Start           Operation = "start"
	Stop            Operation = "stop"
	Restart         Operation = "restart"
	Logs            Operation = "logs"
	VerifyListener  Operation = "verifyListener"
	SyncProxyBackup Operation = "syncProxyBackup"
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
	Operation Operation       `json:"operation"`
	Protocol  int             `json:"protocol,omitempty"`
	Config    json.RawMessage `json:"config,omitempty"`
	Listener  string          `json:"listener,omitempty"`
	Proxy     *ProxyBackup    `json:"proxy,omitempty"`
	Version   string          `json:"version,omitempty"`
	Mode      string          `json:"mode,omitempty"`
	LogAfter  uint64          `json:"logAfter,omitempty"`
}

type Log struct {
	Sequence uint64 `json:"sequence"`
	Text     string `json:"text"`
}

type Snapshot struct {
	Version   string `json:"version,omitempty"`
	PID       uint32 `json:"pid,omitempty"`
	Mode      string `json:"mode,omitempty"`
	LastError string `json:"lastError,omitempty"`
}

type Response struct {
	UploadSize int64    `json:"uploadSize,omitempty"`
	Error      string   `json:"error,omitempty"`
	Status     Snapshot `json:"status"`
	Logs       []Log    `json:"logs,omitempty"`
	Owned      bool     `json:"owned,omitempty"`
	Event      string   `json:"event,omitempty"`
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
