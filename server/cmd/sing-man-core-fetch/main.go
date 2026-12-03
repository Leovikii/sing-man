package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/Leovikii/sing-man/server/internal/corefetch"
)

type request struct {
	corefetch.Options
	Path string `json:"path,omitempty"`
}

type progressWriter struct {
	encoder      *json.Encoder
	size, offset int64
	percent      int64
}

func (writer *progressWriter) Write(data []byte) (int, error) {
	writer.offset += int64(len(data))
	percent := min(writer.offset*100/writer.size, 99)
	if percent != writer.percent {
		writer.percent = percent
		if err := writer.encoder.Encode(map[string]int64{"progress": percent}); err != nil {
			return 0, err
		}
	}
	return len(data), nil
}

func run(input io.Reader, output io.Writer) error {
	decoder := json.NewDecoder(io.LimitReader(input, 8192))
	decoder.DisallowUnknownFields()
	var request request
	if err := decoder.Decode(&request); err != nil {
		return fmt.Errorf("invalid sing-box download request")
	}
	request.Platform, request.Arch = "windows", runtime.GOARCH
	client, err := corefetch.New(request.Options)
	if err != nil {
		return err
	}
	defer client.Close()
	ctx := context.Background()
	asset, err := client.Resolve(ctx)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(output)
	if request.Path != "" {
		progress := &progressWriter{encoder: encoder, size: asset.Size}
		if err := client.Download(ctx, asset, request.Path, progress); err != nil {
			return err
		}
	}
	return encoder.Encode(map[string]corefetch.Asset{"asset": asset})
}

func main() {
	if err := run(os.Stdin, os.Stdout); err != nil {
		json.NewEncoder(os.Stdout).Encode(map[string]string{"error": err.Error()})
		os.Exit(1)
	}
}
