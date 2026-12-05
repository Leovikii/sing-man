package configuration

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestLogLevelOverridePreservesOtherFields(t *testing.T) {
	raw := []byte("{\n  \"log\": {\"level\":\"warn\",\"timestamp\":false},\n  \"other\": true\n}\n")
	unchanged, err := ApplyLogLevel(raw, "")
	if err != nil || !bytes.Equal(raw, unchanged) {
		t.Fatal("default log level did not preserve configuration bytes")
	}
	changed, err := ApplyLogLevel(raw, "debug")
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Log struct {
			Level     string
			Timestamp *bool
		}
		Other bool
	}
	if err := json.Unmarshal(changed, &decoded); err != nil || decoded.Log.Level != "debug" ||
		decoded.Log.Timestamp == nil || *decoded.Log.Timestamp || !decoded.Other {
		t.Fatalf("log override changed unrelated fields: %s (%v)", changed, err)
	}
	if _, err := ApplyLogLevel([]byte(`{"log":true}`), "debug"); err == nil {
		t.Fatal("override accepted an invalid log section")
	}
}
