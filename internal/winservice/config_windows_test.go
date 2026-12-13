package winservice

import "testing"

func TestServiceConfigKeepsFilesystemPathsInItsWorkingDirectory(t *testing.T) {
	valid := `{"services":[{"dashboard":{"path":"sing-man-dashboard"}}],"outbounds":[{"transport":{"path":"/ws"}}]}`
	if _, err := serviceConfig([]byte(valid)); err != nil {
		t.Fatal(err)
	}
	for _, configuration := range []string{
		`{"route":{"rule_set":[{"type":"local","path":"../outside"}]}}`,
		`{"outbounds":[{"tls":{"certificate_path":["C:/outside"]}}]}`,
		`{"log":{"output":"C:/outside"}}`,
		`{"inbounds":[{"set_system_proxy":true}]}`,
		`{"services":[{"type":"api","dashboard":{"download_url":"https://example.invalid/ui.zip"}}]}`,
		`{"experimental":{"clash_api":{"external_ui_download_url":"https://example.invalid/assets.zip"}}}`,
		`{"route":{"rule_set":[{"path":"safe","PATH":"../outside"}]}}`,
	} {
		if _, err := serviceConfig([]byte(configuration)); err == nil {
			t.Errorf("accepted unsafe service configuration %s", configuration)
		}
	}
}
