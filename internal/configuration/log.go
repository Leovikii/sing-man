package configuration

import (
	"encoding/json"
	"errors"
)

func ApplyLogLevel(raw []byte, level string) ([]byte, error) {
	if level == "" {
		return raw, nil
	}
	var config map[string]json.RawMessage
	if err := json.Unmarshal(raw, &config); err != nil || config == nil {
		return nil, errors.New("configuration is not a JSON object")
	}
	fields, err := logFields(config)
	if err != nil {
		return nil, err
	}
	fields["level"], _ = json.Marshal(level)
	config["log"], _ = json.Marshal(fields)
	return json.Marshal(config)
}

func logFields(config map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	fields := make(map[string]json.RawMessage)
	if log := config["log"]; log != nil {
		if err := json.Unmarshal(log, &fields); err != nil {
			return nil, errors.New("configuration does not support a log level override")
		}
		if fields == nil {
			fields = make(map[string]json.RawMessage)
		}
		if string(fields["disabled"]) == "true" {
			return nil, errors.New("logging is disabled in this configuration")
		}
	}
	return fields, nil
}
