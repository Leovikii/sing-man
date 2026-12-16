package configuration

import (
	"strings"
	"testing"
)

func TestPublicLog(t *testing.T) {
	for _, line := range []string{"HTTPS://example.org/sub?token=sensitive", "vless://sensitive@example.org", `{"password":"sensitive value"}`, "Authorization: Bearer sensitive", "secret=\x1b[31msensitive", "private_key: sensitive"} {
		if strings.Contains(PublicLog(line), "sensitive") {
			t.Error("credential leaked")
		}
	}
	const reason = "domain resolver not found: local"
	if PublicLog(reason) != reason {
		t.Fatal("removed non-sensitive diagnostic")
	}
}
