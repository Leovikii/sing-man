package winservice

import (
	"bytes"
	"encoding/binary"
	"io"
	"testing"
)

func TestFrameLeavesPackageBytesUnread(t *testing.T) {
	var stream bytes.Buffer
	request := Request{Operation: InstallCore, Version: "1.14.8"}
	if err := WriteFrame(&stream, request); err != nil {
		t.Fatal(err)
	}
	stream.WriteString("package")
	var result Request
	if err := ReadFrame(&stream, &result); err != nil {
		t.Fatal(err)
	}
	if result.Operation != request.Operation || result.Version != request.Version {
		t.Fatalf("decoded request = %+v", result)
	}
	if got, _ := io.ReadAll(&stream); string(got) != "package" {
		t.Fatalf("remaining payload = %q", got)
	}
}

func TestFrameRejectsInvalidLength(t *testing.T) {
	for _, size := range []uint32{0, maxFrame + 1} {
		var stream bytes.Buffer
		if err := binary.Write(&stream, binary.LittleEndian, size); err != nil {
			t.Fatal(err)
		}
		if err := ReadFrame(&stream, new(Request)); err == nil {
			t.Fatalf("accepted frame length %d", size)
		}
	}
}
