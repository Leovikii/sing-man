package configuration

import (
	"errors"
	"regexp"
)

var logColor = regexp.MustCompile("\x1b\\[[0-9;]*m")
var logURL = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^\s"'<>]+`)
var logSecret = regexp.MustCompile(`(?i)\b(password|secret|token|authorization|uuid|private[_-]?key|client[_-]?key)\b["']?\s*[:=].*`)

// PublicLog removes sensitive values before diagnostics are truncated or returned.
func PublicLog(line string) string {
	line = logColor.ReplaceAllString(line, "")
	line = logURL.ReplaceAllString(line, "[URL]")
	return logSecret.ReplaceAllString(line, "$1: [redacted]")
}

type Problem struct{ Code, Detail string }

func (p Problem) Error() string { return p.Detail }

func ErrorNotice(err error) map[string]any {
	message := map[string]string{"text": PublicLog(err.Error())}
	var problem Problem
	if errors.As(err, &problem) {
		message["code"] = problem.Code
	}
	return map[string]any{"intent": "error", "message": message}
}
