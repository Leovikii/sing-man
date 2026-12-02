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
	"github.com/Leovikii/sing-man/server/internal/platform"
	"github.com/Leovikii/sing-man/server/internal/server"
	"github.com/Leovikii/sing-man/server/internal/store"
)

var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: sing-man version|setup|passwd|listen|serve|worker|boot")
	}
	if args[0] == "version" || args[0] == "--version" {
		fmt.Println("Sing Man " + version)
		return nil
	}
	if err := platform.Require(); err != nil {
		return err
	}
	switch args[0] {
	case "serve":
		return serve()
	case "health":
		return manager.WaitApp(context.Background(), version)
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
	case "install-core":
		if os.Geteuid() != 0 {
			return errors.New("run install-core as root")
		}
		switch len(args) {
		case 1:
			return manager.InstallMissingCore(context.Background(), "", "")
		case 3:
			return manager.InstallMissingCore(context.Background(), args[1], args[2])
		default:
			return errors.New("usage: sing-man install-core [version verified-apk]")
		}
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
		if os.Geteuid() != 0 {
			return errors.New("run setup as root")
		}
		lock, err := manager.Lock()
		if err != nil {
			return err
		}
		defer lock.Close()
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
		if options.NArg() != 0 {
			return errors.New("unexpected setup arguments")
		}
		password, err := readPassword()
		if err != nil {
			return err
		}
		var extra []string
		if *names != "" {
			extra = strings.Split(*names, ",")
		}
		return server.Setup(manager.ConfigDir, *bind, password, extra, gid)
	case "passwd":
		if len(args) != 1 {
			return errors.New("usage: sing-man passwd (password on standard input)")
		}
		if os.Geteuid() != 0 {
			return errors.New("run passwd as root")
		}
		password, err := readPassword()
		if err != nil {
			return err
		}
		return changeSite(func(site *server.Site) error { return site.ResetPassword(password) })
	case "listen":
		if os.Geteuid() != 0 {
			return errors.New("run listen as root")
		}
		options := flag.NewFlagSet("listen", flag.ContinueOnError)
		bind := options.String("bind", "", "management IP and HTTPS port")
		names := options.String("names", "", "additional management names or IPs separated by commas")
		if err := options.Parse(args[1:]); err != nil {
			return err
		}
		if *bind == "" || options.NArg() != 0 {
			return errors.New("usage: sing-man listen --bind <IP:port> [--names <names>]")
		}
		var extra []string
		options.Visit(func(option *flag.Flag) {
			if option.Name == "names" {
				extra = strings.Split(*names, ",")
			}
		})
		return changeSite(func(site *server.Site) error {
			if err := site.SetListener(*bind, extra); err != nil {
				return err
			}
			return site.CheckCertificate(filepath.Join(manager.ConfigDir, "https.crt"), filepath.Join(manager.ConfigDir, "https.key"))
		})
	default:
		return errors.New("unknown Sing Man command")
	}
}

func readPassword() (string, error) {
	fmt.Fprintln(os.Stderr, "Read administrator password from standard input.")
	data, err := io.ReadAll(io.LimitReader(os.Stdin, 1024))
	return strings.TrimRight(string(data), "\r\n"), err
}

func changeSite(change func(*server.Site) error) error {
	lock, err := manager.Lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := manager.CheckMaintenance(); err != nil {
		return err
	}
	file := filepath.Join(manager.ConfigDir, "host.json")
	previous, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var site server.Site
	if err := json.Unmarshal(previous, &site); err != nil {
		return err
	}
	if err := change(&site); err != nil {
		return err
	}
	data, err := json.Marshal(site)
	if err != nil {
		return err
	}
	if err := store.Replace(file, append(data, '\n')); err != nil {
		return err
	}
	ctx := context.Background()
	if err = platform.Service(ctx, "sing-man", "restart"); err == nil {
		err = manager.WaitApp(ctx, version)
	}
	if err != nil {
		if rollback := store.Replace(file, previous); rollback != nil {
			return errors.Join(err, rollback)
		}
		restart := platform.Service(ctx, "sing-man", "restart")
		if restart == nil {
			restart = manager.WaitApp(ctx, version)
		}
		return errors.Join(err, restart)
	}
	fmt.Println("https://" + site.Bind + "/")
	return nil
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
	check, err := appUpdateCommand("checkUpdate")
	if err != nil {
		return err
	}
	switch check.State {
	case "latest":
		fmt.Println("Sing Man is up to date.")
		return nil
	case "available":
		if _, err := appUpdateCommand("installUpdate"); err != nil {
			return err
		}
	case "updating":
	default:
		if check.Error != "" {
			return errors.New(check.Error)
		}
		return errors.New("application updates are unavailable")
	}
	fmt.Println("Application update requested. See the version row for the result.")
	return nil
}

type appUpdateStatus struct{ State, Error string }

func appUpdateCommand(kind string) (appUpdateStatus, error) {
	var status appUpdateStatus
	data, err := json.Marshal(map[string]string{"kind": kind, "target": "app"})
	if err != nil {
		return status, err
	}
	response, err := workerClient().Post("http://worker/commands", "application/json", strings.NewReader(string(data)))
	if err != nil {
		return status, err
	}
	defer response.Body.Close()
	var result struct {
		Notice  *struct{ Message struct{ Text string } }
		Updates map[string]appUpdateStatus
	}
	if response.StatusCode != http.StatusOK {
		return status, errors.New("update request failed")
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return status, err
	}
	if result.Notice != nil {
		return status, errors.New(result.Notice.Message.Text)
	}
	return result.Updates["app"], nil
}

func serve() error {
	dir := manager.ConfigDir
	site, err := store.Read[server.Site](filepath.Join(dir, "host.json"))
	if err != nil {
		return err
	}
	web := server.Web{
		Site: site, Version: version, Platform: platform.Label(), Files: assets.Frontend(),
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
			if platform.Debian() {
				// Recovery can restart this worker and must run in its own unit.
				if err := exec.Command("/usr/bin/systemd-run", "--quiet", "--collect", "--unit=sing-man-recover-app", executable, "recover-app").Run(); err != nil {
					log.Printf("application recovery: %v", err)
				}
			} else {
				recovery := exec.Command(executable, "recover-app")
				recovery.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
				if recovery.Start() == nil {
					go recovery.Wait()
				}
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
