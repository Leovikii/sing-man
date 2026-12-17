package main

import (
	"net/http"
	"testing"
)

func TestWebviewRedirect(t *testing.T) {
	for _, url := range []string{"https://edge.microsoft.com/a", "https://notmicrosoft.com", "http://edge.microsoft.com", "https://x@edge.microsoft.com"} {
		r, err := http.NewRequest("GET", url, nil)
		if err != nil || (checkWebviewRedirect(r, nil) == nil) != (url == "https://edge.microsoft.com/a") || checkWebviewRedirect(r, make([]*http.Request, 9)) == nil {
			t.Fatal(url)
		}
	}
}
func TestUpdateCommandLine(t *testing.T) {
	if got := updateCommandLine(`C:\Test Folder\setup.exe`, `C:\Program Files\Sing Man`); got != `"C:\Test Folder\setup.exe" /S /UPDATE /D=C:\Program Files\Sing Man` {
		t.Fatal(got)
	}
}
