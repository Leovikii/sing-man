package winservice

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Leovikii/sing-man/internal/configuration"
)

func serviceConfig(raw json.RawMessage) ([]byte, error) {
	if len(raw) == 0 || len(raw) > configuration.MaxSize {
		return nil, errors.New("invalid kernel configuration size")
	}
	var config map[string]any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if err := decoder.Decode(&config); err != nil || config == nil {
		return nil, errors.New("kernel configuration must be a JSON object")
	}
	if err := checkConfigPaths(config, nil); err != nil {
		return nil, err
	}
	canonical, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	candidate, _, _, err := configuration.WindowsCoreConfig(canonical)
	return candidate, err
}

func checkConfigPaths(value any, path []string) error {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if err := checkConfigPaths(item, path); err != nil {
				return err
			}
		}
	case map[string]any:
		seen := make(map[string]bool, len(typed))
		for field, item := range typed {
			key := strings.ToLower(field)
			if seen[key] {
				return fmt.Errorf("duplicate kernel configuration field %s", field)
			}
			seen[key] = true
			if key == "set_system_proxy" && item != false {
				return errors.New("system proxy changes belong to the desktop application")
			}
			if key == "external_ui_download_url" && slices.Equal(path, []string{"experimental", "clash_api"}) ||
				key == "download_url" && slices.Equal(path, []string{"services", "dashboard"}) {
				return errors.New("external dashboard downloads are unavailable in the Windows service")
			}
			listenerPath := key == "path" && slices.Contains(path, "transport")
			if (!listenerPath && key == "path") || key == "external_ui" ||
				strings.HasSuffix(key, "_path") || strings.HasSuffix(key, "_directory") || strings.HasSuffix(key, "_file") {
				if _, options := item.(map[string]any); !options {
					if !localPathOption(item) {
						return fmt.Errorf("kernel configuration field %s must use a filename in the service working directory", field)
					}
				}
			}
			if key == "output" && len(path) == 1 && path[0] == "log" {
				if output, ok := item.(string); ok && output != "" && output != "stdout" && output != "stderr" {
					return errors.New("kernel logs must use stdout or stderr")
				}
			}
			if err := checkConfigPaths(item, append(path, key)); err != nil {
				return err
			}
		}
	}
	return nil
}

func localPathOption(value any) bool {
	switch typed := value.(type) {
	case string:
		return typed == "" || localFilename(typed)
	case []any:
		return slices.ContainsFunc(typed, func(entry any) bool { return !localPathOption(entry) }) == false
	default:
		return true
	}
}

func localFilename(path string) bool {
	return filepath.IsLocal(path) && path != "." && !strings.ContainsAny(path, "/\\:") && strings.TrimRight(path, " .") == path
}
