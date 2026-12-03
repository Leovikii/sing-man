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
		fmt.Fprintln(os.Stderr, err)
		if len(os.Args) > 1 && os.Args[1] == "install-core" && errors.Is(err, syscall.ENOSPC) {
			os.Exit(28)
		}
		os.Exit(1)
	}
}

var commands = [...]struct{ name, arguments, description string }{
	{"status", "", "Show the WebUI, worker and boot status"},
	{"start", "", "Start the WebUI and worker"},
	{"stop", "", "Stop the WebUI and worker"},
	{"restart", "", "Restart the WebUI and worker"},
	{"enable", "", "Enable startup at boot"},
	{"disable", "", "Disable startup at boot"},
	{"health", " [--url]", "Check that the WebUI is ready"},
	{"version", "", "Show the installed version"},
	{"setup", " [--bind IP:PORT] [--names NAMES]", "Initialize the WebUI using a password from stdin"},
	{"passwd", "", "Reset the WebUI password from stdin"},
	{"listen", " --bind IP:PORT [--names NAMES]", "Change the WebUI address"},
	{"update", " app VERSION [MIRROR]", "Update Sing Man to a published version"},
	{"uninstall", "", "Uninstall Sing Man"},
	{"recover-app", "", "Recover an interrupted update"},
	{"install-core", " [--preview] [--connection URL]", "Install the latest eligible sing-box package"},
	{"apply-update", " TARGET TASK-ID", ""},
	{"serve", "", ""}, {"worker", "", ""}, {"boot", "", ""}, {"relinquish", "", ""},
}

func helpFlag(value string) bool { return value == "-h" || value == "--help" }

func run(args []string) error {
	if len(args) == 0 || (len(args) == 1 && helpFlag(args[0])) {
		fmt.Println("Usage: sing-man <command> [options]\n\nCommands:")
		for _, command := range commands {
			if command.description != "" {
				fmt.Printf("  %-13s %s\n", command.name, command.description)
			}
		}
		fmt.Println("\nRun 'sing-man <command> -h' for command usage.")
		return nil
	}
	if len(args) == 1 && args[0] == "--version" {
		fmt.Println("Sing Man " + version)
		return nil
	}
	var usage string
	for _, command := range commands {
		if args[0] != command.name {
			continue
		}
		usage = "Usage: sing-man " + command.name + command.arguments
		if len(args) == 2 && helpFlag(args[1]) {
			fmt.Println(usage)
			if command.description != "" {
				fmt.Println(command.description)
			}
			return nil
		}
		if len(args) > 1 && command.arguments == "" {
			return fmt.Errorf("unexpected argument %q\n%s", args[1], usage)
		}
		break
	}
	if usage == "" {
		return fmt.Errorf("unknown command %q. Run 'sing-man -h' for help", args[0])
	}
	if args[0] == "version" {
		fmt.Println("Sing Man " + version)
		return nil
	}
	if err := platform.Require(); err != nil {
		return err
	}
	switch args[0] {
	case "status":
		status, err := platform.ReadPanelStatus(context.Background())
		fmt.Printf("WebUI: %s\nWorker: %s\nStartup at boot: %s\n", status.WebUI, status.Worker, status.Boot)
		return err
	case "start", "stop", "restart", "enable", "disable":
		return controlPanel(args[0])
	case "serve":
		return serve()
	case "health":
		if len(args) != 1 && (len(args) != 2 || args[1] != "--url") {
			return errors.New(usage)
		}
		if err := manager.WaitApp(context.Background(), version); err != nil || len(args) == 1 {
			return err
		}
		site, err := store.Read[server.Site](filepath.Join(manager.ConfigDir, "host.json"))
		if err != nil {
			return err
		}
		return printSiteURL(site)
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
		options := flag.NewFlagSet("install-core", flag.ContinueOnError)
		preview := options.Bool("preview", false, "include preview core packages")
		connection := options.String("connection", "", "HTTP/SOCKS5 proxy or HTTPS download relay")
		if err := options.Parse(args[1:]); err != nil {
			return err
		}
		if options.NArg() != 0 {
			return errors.New(usage)
		}
		return manager.InstallMissingCore(context.Background(), *connection, *preview)
	case "apply-update":
		if len(args) != 3 {
			return errors.New(usage)
		}
		return manager.RunUpdate(context.Background(), args[1], args[2], version)
	case "update":
		if len(args) < 3 || len(args) > 4 || args[1] != "app" || strings.HasPrefix(args[2], "-") {
			return errors.New(usage)
		}
		mirror := ""
		if len(args) == 4 {
			mirror = args[3]
		}
		if err := manager.RequestAppUpdate(version, args[2], mirror); err != nil {
			return err
		}
		fmt.Println("Application update requested. See the WebUI for the result.")
		return nil
	case "setup":
		options := flag.NewFlagSet("setup", flag.ContinueOnError)
		options.SetOutput(io.Discard)
		bind := options.String("bind", "127.0.0.1:8443", "")
		names := options.String("names", "", "")
		if err := options.Parse(args[1:]); err != nil {
			return fmt.Errorf("%w\n%s", err, usage)
		}
		if options.NArg() != 0 {
			return fmt.Errorf("unexpected argument %q\n%s", options.Arg(0), usage)
		}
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
		if os.Geteuid() != 0 {
			return errors.New("run passwd as root")
		}
		password, err := readPassword()
		if err != nil {
			return err
		}
		return changeSite(func(site *server.Site) error { return site.ResetPassword(password) })
	case "listen":
		options := flag.NewFlagSet("listen", flag.ContinueOnError)
		options.SetOutput(io.Discard)
		bind := options.String("bind", "", "")
		names := options.String("names", "", "")
		if err := options.Parse(args[1:]); err != nil {
			return fmt.Errorf("%w\n%s", err, usage)
		}
		if *bind == "" || options.NArg() != 0 {
			return errors.New(usage)
		}
		if os.Geteuid() != 0 {
			return errors.New("run listen as root")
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

func controlPanel(action string) error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("run 'sing-man %s' as root", action)
	}
	lock, err := manager.Lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := manager.CheckMaintenance(); err != nil {
		return err
	}
	if action == "start" || action == "restart" {
		if _, err := os.Stat(filepath.Join(manager.ConfigDir, "host.json")); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return errors.New("WebUI is not initialized. Run 'sing-man setup -h'")
			}
			return err
		}
	}
	return platform.PanelAction(context.Background(), action)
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
	return printSiteURL(site)
}

func printSiteURL(site server.Site) error {
	authority, _, err := site.Access()
	if err != nil {
		return err
	}
	fmt.Println("https://" + authority + "/")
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
