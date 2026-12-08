package main

import (
	"testing"

	"golang.org/x/sys/windows"
)

func TestDesktopIntegrityPolicy(t *testing.T) {
	for _, tc := range []struct {
		integrity uint32
		elevated  bool
		medium    bool
		high      bool
	}{
		{0x1000, false, false, false},
		{mediumRID, false, true, false},
		{0x2100, false, true, false},
		{mediumRID, true, false, false},
		{highRID, false, false, false},
		{highRID, true, false, true},
		{systemRID, true, false, false},
	} {
		if got := mediumDesktop(tc.integrity, tc.elevated); got != tc.medium {
			t.Errorf("integrity %#x elevated=%t: medium=%t, want %t", tc.integrity, tc.elevated, got, tc.medium)
		}
		if got := highDesktop(tc.integrity, tc.elevated); got != tc.high {
			t.Errorf("integrity %#x elevated=%t: high=%t, want %t", tc.integrity, tc.elevated, got, tc.high)
		}
	}
	token := windows.GetCurrentProcessToken()
	level, err := tokenIntegrity(token)
	if err != nil {
		t.Fatal(err)
	}
	if got := sameElevatedDesktop(token, level); got != highDesktop(level, token.IsElevated()) {
		t.Fatalf("same-user fallback=%t for integrity %#x", got, level)
	}
}
