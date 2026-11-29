package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Leovikii/sing-man/server/assets"
	"github.com/Leovikii/sing-man/server/internal/manager"
	"github.com/Leovikii/sing-man/server/internal/platform/openwrt"
	"github.com/Leovikii/sing-man/server/internal/server"
	"github.com/Leovikii/sing-man/server/internal/store"
)

var version = "0.0.0-dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: sing-man version|setup|serve|worker|boot")
	}
	if args[0] == "version" || args[0] == "--version" {
		fmt.Println("Sing Man " + version)
		return nil
	}
	if err := openwrt.Require(); err != nil {
		return err
	}
	switch args[0] {
	case "serve":
		return serve()
	case "worker":
		return worker()
	case "boot":
		return manager.Boot(context.Background())
	case "relinquish":
		return manager.Relinquish(context.Background())
	case "uninstall":
		return manager.Uninstall(context.Background())
	case "recover-app":
		return manager.RecoverApp(context.Background())
	case "apply-update":
		if len(args) != 3 {
			return errors.New("update target and task ID are required")
		}
		return manager.RunUpdate(context.Background(), args[1], args[2], version)
	case "update":
		if len(args) != 2 || args[1] != "app" {
			return errors.New("usage: sing-man update app")
		}
		return requestAppUpdate()
	case "setup":
		account, err := user.Lookup("sing-man")
		if err != nil {
			return err
		}
		gid, err := strconv.Atoi(account.Gid)
		if err != nil {
			return err
		}
		options := flag.NewFlagSet("setup", flag.ContinueOnError)
		bind := options.String("bind", "127.0.0.1:8443", "management IP and HTTPS port")
		names := options.String("names", "", "additional management names or IPs separated by commas")
		if err := options.Parse(args[1:]); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "Enter the administrator password on standard input.")
		password, err := io.ReadAll(io.LimitReader(os.Stdin, 1024))
		if err != nil {
			return err
		}
		var extra []string
		if *names != "" {
			extra = strings.Split(*names, ",")
		}
		return server.Setup(manager.ConfigDir, *bind, strings.TrimRight(string(password), "\r\n"), extra, gid)
	default:
		return errors.New("unknown Sing Man command")
	}
}

func workerClient() *http.Client {
	dialer := net.Dialer{Timeout: 3 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", manager.Socket)
		},
	}
	return &http.Client{Transport: transport, Timeout: 85 * time.Second}
}

func requestAppUpdate() error {
	response, err := workerClient().Post("http://worker/commands", "application/json", strings.NewReader(`{"kind":"installUpdate","target":"app"}`))
	if err != nil {
		return err
	}
	defer response.Body.Close()
	var result struct {
		Notice *struct{ Message struct{ Text string } }
	}
	if response.StatusCode != http.StatusOK {
		return errors.New("update request failed")
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return err
	}
	if result.Notice != nil {
		return errors.New(result.Notice.Message.Text)
	}
	fmt.Println("Application update requested. See the version row for the result.")
	return nil
}

func serve() error {
	dir := manager.ConfigDir
	site, err := store.Read[server.Site](filepath.Join(dir, "host.json"))
	if err != nil {
		return err
	}
	web := server.Web{
		Site: site, Version: version, Files: assets.Frontend(),
		Worker: workerClient(),
	}
	listener := http.Server{
		Addr: site.Bind, Handler: web.Handler(), TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12},
		ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 40 * time.Second, MaxHeaderBytes: 32 << 10,
	}
	return listener.ListenAndServeTLS(filepath.Join(dir, "https.crt"), filepath.Join(dir, "https.key"))
}

func worker() error {
	for _, dir := range []string{manager.RunDir, manager.StateDir, manager.ConfigDir} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
	}
	if err := manager.Recover(context.Background()); err != nil {
		log.Printf("transaction recovery: %v", err)
	}
	if _, err := os.Stat(manager.StateDir + "/app.pending"); err == nil {
		if executable, err := os.Executable(); err == nil {
			recovery := exec.Command(executable, "recover-app")
			recovery.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			if recovery.Start() == nil {
				go recovery.Wait()
			}
		}
	}
	account, err := user.Lookup("sing-man")
	if err != nil {
		return err
	}
	uid, err := strconv.Atoi(account.Uid)
	if err != nil {
		return err
	}
	gid, err := strconv.Atoi(account.Gid)
	if err != nil {
		return err
	}
	listener, err := server.WorkerListener(manager.Socket, uid, gid)
	if err != nil {
		return err
	}
	defer listener.Close()
	data, err := fs.ReadFile(assets.Frontend(), "preferences.defaults.json")
	if err != nil {
		return err
	}
	app := manager.Manager{Version: version}
	if err := json.Unmarshal(data, &app.Defaults); err != nil {
		return err
	}
	httpd := http.Server{
		Handler: app.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 40 * time.Second,
		MaxHeaderBytes: 16 << 10,
	}
	return httpd.Serve(listener)
}
