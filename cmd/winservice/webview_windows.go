package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const webviewKey = `Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`

func webviewInstalled() bool {
	installed := func(hive registry.Key, name string, view uint32) bool {
		key, err := registry.OpenKey(hive, name, registry.QUERY_VALUE|view)
		if err != nil {
			return false
		}
		defer key.Close()
		value, _, err := key.GetStringValue("pv")
		return err == nil && value != "" && value != "0.0.0.0"
	}
	for _, view := range []uint32{registry.WOW64_32KEY, registry.WOW64_64KEY} {
		if installed(registry.LOCAL_MACHINE, webviewKey, view) {
			return true
		}
	}
	if token, err := desktopToken(); err == nil {
		defer token.Close()
		user, err := token.GetTokenUser()
		if err == nil {
			return installed(registry.USERS, user.User.Sid.String()+`\`+webviewKey, 0)
		}
	}
	return installed(registry.CURRENT_USER, webviewKey, 0)
}

func ensureWebview() error {
	if webviewInstalled() {
		return nil
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(filepath.Dir(executable), "webview-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "MicrosoftEdgeWebview2Setup.exe")
	if err := downloadWebview(file); err != nil {
		return err
	}
	if err := verifyMicrosoft(file); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, file, "/silent", "/install")
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	err = cmd.Run()
	if webviewInstalled() {
		return nil
	}
	return errors.Join(errors.New("WebView2 runtime was not registered"), err)
}

func downloadWebview(file string) error {
	client := &http.Client{
		Timeout: 90 * time.Second,
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if len(via) > 8 || next.URL.Scheme != "https" || next.URL.User != nil ||
				!strings.HasSuffix(strings.ToLower(next.URL.Hostname()), ".microsoft.com") {
				return errors.New("unexpected WebView2 download redirect")
			}
			return nil
		},
	}
	response, err := client.Get("https://go.microsoft.com/fwlink/p/?LinkId=2124703")
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Microsoft WebView2 download returned HTTP %d", response.StatusCode)
	}
	out, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	const limit = 16 << 20
	size, err := io.Copy(out, io.LimitReader(response.Body, limit+1))
	if err := errors.Join(err, out.Close()); err != nil {
		return err
	}
	if size == 0 || size > limit {
		return errors.New("invalid WebView2 bootstrapper size")
	}
	return nil
}

func verifyMicrosoft(path string) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	file := windows.WinTrustFileInfo{Size: uint32(unsafe.Sizeof(windows.WinTrustFileInfo{})), FilePath: name}
	trust := windows.WinTrustData{
		Size: uint32(unsafe.Sizeof(windows.WinTrustData{})), UIChoice: windows.WTD_UI_NONE,
		UnionChoice: windows.WTD_CHOICE_FILE, FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&file),
		StateAction: windows.WTD_STATEACTION_VERIFY, RevocationChecks: windows.WTD_REVOKE_WHOLECHAIN,
	}
	action := &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2
	err = windows.WinVerifyTrustEx(windows.InvalidHWND, action, &trust)
	defer func() {
		trust.StateAction = windows.WTD_STATEACTION_CLOSE
		windows.WinVerifyTrustEx(windows.InvalidHWND, action, &trust)
	}()
	if err != nil {
		return fmt.Errorf("verify WebView2 Authenticode signature: %w", err)
	}
	wintrust := windows.NewLazySystemDLL("wintrust.dll")
	provider, _, _ := wintrust.NewProc("WTHelperProvDataFromStateData").Call(uintptr(trust.StateData))
	if provider == 0 {
		return errors.New("WebView2 signing certificate is missing")
	}
	signer, _, _ := wintrust.NewProc("WTHelperGetProvSignerFromChain").Call(provider, 0, 0, 0)
	if signer == 0 {
		return errors.New("WebView2 signing certificate is missing")
	}
	cert, _, _ := wintrust.NewProc("WTHelperGetProvCertFromChain").Call(signer, 0)
	if cert == 0 {
		return errors.New("WebView2 signing certificate is missing")
	}
	type providerCert struct {
		size    uint32
		context *windows.CertContext
	}
	var certificate providerCert
	if err := windows.ReadProcessMemory(windows.CurrentProcess(), cert, (*byte)(unsafe.Pointer(&certificate)), unsafe.Sizeof(certificate), nil); err != nil {
		return err
	}
	if certificate.context == nil {
		return errors.New("WebView2 signing certificate is missing")
	}
	organizationOID, _ := windows.BytePtrFromString("2.5.4.10")
	var buffer [128]uint16
	count, _, _ := windows.NewLazySystemDLL("crypt32.dll").NewProc("CertGetNameStringW").Call(
		uintptr(unsafe.Pointer(certificate.context)), windows.CERT_NAME_ATTR_TYPE, 0, uintptr(unsafe.Pointer(organizationOID)),
		uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)))
	if count == 0 || windows.UTF16ToString(buffer[:]) != "Microsoft Corporation" {
		return errors.New("WebView2 bootstrapper was not signed by Microsoft")
	}
	return nil
}
