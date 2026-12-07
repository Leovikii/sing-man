package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/Leovikii/sing-man/internal/winservice"
	"golang.org/x/sys/windows"
)

func main() {
	if len(os.Args) == 1 {
		if err := winservice.Run(); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--install-app-update" {
		if err := installApplicationUpdate(os.Args[2]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--interrupt-core" {
		token, err := windows.GetCurrentProcessToken().GetTokenUser()
		if err != nil || !token.User.Sid.IsWellKnown(windows.WinLocalSystemSid) {
			log.Fatal("console helper requires the kernel service identity")
		}
		if err := winservice.InterruptPrivateConsole(os.Args[2]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) != 2 {
		log.Fatal("invalid service command")
	}
	var err error
	switch os.Args[1] {
	case "--register":
		err = winservice.Register()
	case "--stop":
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		err = winservice.StopService(ctx)
		cancel()
	case "--unregister":
		err = winservice.Unregister()
	case "--ensure-webview":
		err = ensureWebview()
	case "--desktop-quit", "--desktop-cleanup", "--desktop-launch", "--desktop-update-failed":
		argument := ""
		if os.Args[1] == "--desktop-quit" {
			argument = "--request-quit"
		} else if os.Args[1] == "--desktop-cleanup" {
			argument = "--prepare-uninstall"
		} else if os.Args[1] == "--desktop-update-failed" {
			argument = "--update-failed"
		}
		var status uint32
		status, err = desktopCommand(argument)
		if err == nil && status != 0 {
			os.Exit(int(status))
		}
	default:
		log.Fatal("invalid service command")
	}
	if err != nil {
		log.Fatal(err)
	}
}
