package main

import (
	"bufio"
	"context"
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
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Leovikii/sing-man/internal/change"
	"golang.org/x/sys/unix"

	"github.com/Leovikii/sing-man/cmd/cli/assets"
	"github.com/Leovikii/sing-man/internal/manager"
	"github.com/Leovikii/sing-man/internal/platform"
	"github.com/Leovikii/sing-man/internal/server"
	"github.com/Leovikii/sing-man/internal/store"
)

var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if len(os.Args) > 2 && os.Args[1] == "core" && (os.Args[2] == "install" || os.Args[2] == "update") && errors.Is(err, syscall.ENOSPC) {
			os.Exit(28)
		}
		os.Exit(1)
	}
}

var commands = []struct{ name, arguments, description string }{
	{"init", " [--webui=true|false] [--bind IP:PORT] [--names NAMES] [--username NAME --password-stdin]", "Initialize Sing Man"},
	{"status", "", "Show service status"},
	{"version", "", "Show the installed version"},
	{"app update", " [--version VERSION]", "Update Sing Man"},
	{"app update-status", "", "Show the last application update"},
	{"app uninstall", "", "Remove Sing Man, settings, credentials and caches"},
	{"core install", " [--preview] [--direct]", "Install sing-box"},
	{"core update", " [--preview] [--direct]", "Update sing-box"},
	{"core update-status", "", "Show the last kernel update"},
	{"core uninstall", " [--direct]", "Remove sing-box and keep profiles"},
	{"core start", "", "Start sing-box"}, {"core stop", "", "Stop sing-box"}, {"core restart", "", "Restart sing-box"},
	{"core enable", "", "Start sing-box at boot"}, {"core disable", "", "Disable sing-box startup"},
	{"core status", "", "Show sing-box status"}, {"core logs", "", "Read sing-box logs"},
	{"webui enable", "", "Enable the WebUI"}, {"webui disable", "", "Disable the WebUI"},
	{"webui start", "", "Start the WebUI and worker"}, {"webui stop", "", "Stop the WebUI and worker"}, {"webui restart", "", "Restart the WebUI and worker"},
	{"webui autostart", " enable|disable", "Set WebUI startup at boot"},
	{"webui status", " [--wait [--url]]", "Show WebUI status or wait for readiness"},
	{"webui listen", " --bind IP:PORT [--names NAMES]", "Change the WebUI listener"},
	{"webui passwd", " [--username NAME]", "Change WebUI credentials"},
	{"webui reset", "", "Clear WebUI credentials and sessions"},
	{"config list", "", "List profiles and IDs"}, {"config show", " ID", "Print saved JSON"}, {"config check", " ID", "Validate a profile"},
	{"config import", " FILE", "Import local JSON"},
	{"config add", " --type subscription|nodes --name NAME", "Read an HTTPS URL from stdin"},
	{"config edit", " ID [--name NAME] [--file FILE | --url-stdin] [--type subscription|nodes]", "Rename or replace a profile"},
	{"config use", " ID", "Use a profile"}, {"config update", " ID", "Refresh a subscription"}, {"config remove", " ID", "Delete a profile"},
	{"override enable", "", "Enable configuration overrides"}, {"override disable", "", "Disable configuration overrides"},
	{"override status", "", "Show configuration overrides"}, {"override ports", " all|config", "Set port scope"}, {"override log", " LEVEL", "Set log level or default"},
	{"apply-update", " TARGET TASK-ID", ""}, {"serve", "", ""}, {"worker", "", ""}, {"boot", "", ""}, {"prepare-uninstall", "", ""},
}

func commandFlags(name string) *flag.FlagSet {
	f := flag.NewFlagSet(name, flag.ContinueOnError)
	f.SetOutput(io.Discard)
	return f
}

func requireRoot() error {
	if os.Geteuid() != 0 {
		return errors.New("run as root")
	}
	return nil
}

func helpFlag(value string) bool { return value == "-h" || value == "--help" }

func run(args []string) error {
	if len(args) == 0 {
		if !interactiveTerminal(os.Stdin, os.Stdout, os.Getenv("TERM")) {
			return run([]string{"--help"})
		}
		if err := platform.Require(); err != nil {
			return err
		}
		return interactive()
	}
	if len(args) == 1 && args[0] == "--version" {
		args[0] = "version"
	}
	group := args[0]
	switch group {
	case "app", "config", "core", "webui", "override":
		if len(args) > 1 && !helpFlag(args[1]) {
			args = append([]string{group + " " + args[1]}, args[2:]...)
		}
	default:
		group = ""
	}
	if len(args) == 1 && helpFlag(args[0]) || group != "" && (args[0] == group && (len(args) == 1 || len(args) == 2 && helpFlag(args[1]))) {
		fmt.Println("Usage: sing-man <command> [options]")
		for _, c := range commands {
			if c.description != "" && (group == "" || strings.HasPrefix(c.name, group+" ")) {
				fmt.Printf("  %-20s %s\n", c.name, c.description)
			}
		}
		fmt.Println("Run sing-man <command> -h for options.")
		return nil
	}
	var usage string
	for _, c := range commands {
		if args[0] != c.name {
			continue
		}
		usage = "Usage: sing-man " + c.name + c.arguments
		if len(args) == 2 && helpFlag(args[1]) {
			fmt.Println(usage)
			fmt.Println(c.description)
			return nil
		}
		if len(args) > 1 && c.arguments == "" {
			return errors.New(usage)
		}
		break
	}
	if usage == "" {
		return errors.New("unknown command. Run 'sing-man -h' for help")
	}
	if args[0] == "version" {
		fmt.Println("Sing Man " + version)
		return nil
	}
	if err := platform.Require(); err != nil {
		return err
	}
	switch args[0] {
	case "init":
		return initialize(args[1:])
	case "config list", "config import", "config add", "config edit", "config show", "config check", "config use", "config update", "config remove":
		return configCommand(args, usage)
	case "core logs":
		for _, line := range manager.Logs(context.Background()) {
			fmt.Println(line)
		}
		return nil
	case "core start", "core stop", "core restart":
		return (manager.Manager{Version: version}).RunLocal(context.Background(), strings.TrimPrefix(args[0], "core "), "")
	case "core enable", "core disable":
		return (manager.Manager{Version: version}).RunLocal(context.Background(), "setCoreBoot", strings.TrimPrefix(args[0], "core "))
	case "core status":
		c, err := platform.Read(context.Background())
		if err != nil {
			return err
		}
		delayed, err := platform.CoreBootDelayed(context.Background())
		if err != nil {
			return err
		}
		fmt.Printf("Running: %t\nStartup at boot: %t\nVersion: %s\n", c.Running, c.Boot || delayed, c.Version)
		return nil
	case "override status":
		settings, err := manager.ReadOverrideSettings(context.Background())
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(settings)
	case "override enable", "override disable":
		value := "off"
		if args[0] == "override enable" {
			value = "on"
		}
		return (manager.Manager{Version: version}).RunLocal(context.Background(), "setConfigOverrides", value)
	case "override ports", "override log":
		if len(args) != 2 {
			return errors.New(usage)
		}
		kind, value := "mode", args[1]
		if args[0] == "override log" {
			kind = "setLogLevel"
			if value == "default" {
				value = ""
			}
		}
		return (manager.Manager{Version: version}).RunLocal(context.Background(), kind, value)
	case "status":
		ctx := context.Background()
		status, err := platform.ReadPanelStatus(ctx)
		fmt.Printf("WebUI: %s\nWorker: %s\nStartup at boot: %s\n", status.WebUI, status.Worker, status.Boot)
		core, coreErr := platform.Read(ctx)
		if coreErr == nil {
			switch {
			case core.Version == "":
				fmt.Println("sing-box: not installed")
			case core.Running:
				fmt.Printf("sing-box: %s (running)\n", core.Version)
			default:
				fmt.Printf("sing-box: %s (stopped)\n", core.Version)
			}
		}
		return errors.Join(err, coreErr)
	case "webui start", "webui stop", "webui restart":
		return controlPanel(strings.TrimPrefix(args[0], "webui "))
	case "webui autostart":
		if len(args) != 2 || args[1] != "enable" && args[1] != "disable" {
			return errors.New(usage)
		}
		return controlPanel(args[1])
	case "webui enable", "webui disable":
		return configureWebUI(context.Background(), args[0] == "webui enable", "", nil)
	case "serve":
		return serve()
	case "webui status":
		if len(args) == 1 {
			status, err := platform.ReadPanelStatus(context.Background())
			if err != nil {
				return err
			}
			fmt.Printf("Enabled: %t\nWebUI: %s\nWorker: %s\nStartup at boot: %s\n", manager.WebUIEnabled(), status.WebUI, status.Worker, status.Boot)
			return nil
		}
		if args[1] != "--wait" || len(args) > 3 || len(args) == 3 && args[2] != "--url" {
			return errors.New(usage)
		}
		if err := manager.WaitApp(context.Background(), version); err != nil || len(args) == 2 {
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
	case "prepare-uninstall":
		return manager.PrepareUninstall(context.Background())
	case "app uninstall":
		if err := requireRoot(); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "Removing Sing Man, settings, WebUI credentials and caches.")
		return manager.Uninstall(context.Background())
	case "core uninstall":
		if err := requireRoot(); err != nil {
			return err
		}
		if len(args) > 2 || (len(args) == 2 && args[1] != "--direct") {
			return errors.New(usage)
		}
		_, accelerate := manager.UpdateOptions("core")
		return manager.UninstallCore(context.Background(), accelerate && len(args) == 1)
	case "core install", "core update":
		if err := requireRoot(); err != nil {
			return err
		}
		options := commandFlags(args[0])
		defaultPreview, accelerate := manager.UpdateOptions("core")
		preview := options.Bool("preview", defaultPreview, "include preview core packages")
		direct := options.Bool("direct", false, "download directly from GitHub")
		upgrade := args[0] == "core update"
		if err := options.Parse(args[1:]); err != nil {
			return err
		}
		if options.NArg() != 0 {
			return errors.New(usage)
		}
		return manager.InstallCore(context.Background(), accelerate && !*direct, *preview, upgrade)
	case "apply-update":
		if len(args) == 2 && args[1] == "app" && os.Geteuid() == 0 {
			return manager.FinishAppUpdate(context.Background())
		}
		if len(args) != 3 {
			return errors.New(usage)
		}
		return manager.RunUpdate(context.Background(), args[1], args[2], version)
	case "app update":
		if len(args) == 1 {
			if err := (manager.Manager{Version: version}).RunCommand(context.Background(), manager.Command{Kind: "checkUpdate", Target: "app"}); err != nil {
				return err
			}
			status := manager.ReadUpdateProgress("app")
			if status.State != "available" {
				return manager.WriteUpdateStatus(os.Stdout, "app")
			}
			if err := (manager.Manager{Version: version}).RunCommand(context.Background(), manager.Command{Kind: "installUpdate", Target: "app", ExpectedVersion: status.Version}); err != nil {
				return err
			}
		} else if len(args) == 3 && args[1] == "--version" {
			if err := manager.RequestAppUpdate(version, args[2]); err != nil {
				return err
			}
		} else {
			return errors.New(usage)
		}
		fmt.Println("Update requested. Run 'sing-man app update-status' for the result.")
		return nil
	case "app update-status", "core update-status":
		if err := requireRoot(); err != nil {
			return err
		}
		target, _, _ := strings.Cut(args[0], " ")
		return manager.WriteUpdateStatus(os.Stdout, target)
	case "webui reset", "webui passwd":
		if err := requireRoot(); err != nil {
			return err
		}
		if args[0] == "webui reset" {
			return resetWebUICredentials(context.Background(), os.Stdout)
		}
		options := commandFlags("webui passwd")

		username := options.String("username", "", "new WebUI administrator username")
		if err := options.Parse(args[1:]); err != nil || options.NArg() != 0 {
			return errors.New(usage)
		}
		password, err := readPassword()
		if err != nil {
			return err
		}
		return changeWebUICredentials(context.Background(), os.Stdout, *username, password)
	case "webui listen":
		options := commandFlags("listen")

		bind := options.String("bind", "", "")
		names := options.String("names", "", "")
		if err := options.Parse(args[1:]); err != nil {
			return fmt.Errorf("%w\n%s", err, usage)
		}
		if *bind == "" || options.NArg() != 0 {
			return errors.New(usage)
		}
		if err := requireRoot(); err != nil {
			return err
		}
		var extra []string
		options.Visit(func(option *flag.Flag) {
			if option.Name == "names" {
				extra = strings.Split(*names, ",")
			}
		})
		return changeListener(context.Background(), os.Stdout, *bind, extra)
	default:
		return errors.New("unknown Sing Man command")
	}
}

func controlPanel(action string) error {
	if err := requireRoot(); err != nil {
		return err
	}
	lock, err := manager.Lock()
	if err != nil {
		return err
	}
	defer change.Notify(change.State)
	defer lock.Close()
	if err := manager.CheckMaintenance(); err != nil {
		return err
	}
	if (action == "start" || action == "restart" || action == "enable") && !manager.WebUIEnabled() {
		return errors.New("WebUI is disabled. Run 'sing-man webui enable' to enable it")
	}
	if action == "start" || action == "restart" {
		if _, err := os.Stat(filepath.Join(manager.ConfigDir, "host.json")); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return errors.New("WebUI is not initialized. Run 'sing-man init -h'")
			}
			return err
		}
		return startWebUI(context.Background(), action)
	}
	return platform.PanelAction(context.Background(), action)
}

func readPassword() (string, error) {
	if terminal, err := unix.IoctlGetTermios(int(os.Stdin.Fd()), unix.TCGETS); err == nil {
		return promptPassword(bufio.NewScanner(os.Stdin), terminal)
	}
	data, err := io.ReadAll(io.LimitReader(os.Stdin, server.MaxRequestBody+3))
	if err != nil {
		return "", err
	}
	if len(data) > server.MaxRequestBody+2 {
		return "", errors.New("password cannot fit in the WebUI sign-in request")
	}
	password := string(data)
	if strings.HasSuffix(password, "\r\n") {
		return strings.TrimSuffix(password, "\r\n"), nil
	}
	return strings.TrimSuffix(password, "\n"), nil
}

func changeWebUICredentials(ctx context.Context, out io.Writer, username, password string) error {
	return changeSiteTo(ctx, func(site *server.Site) error {
		if username == "" {
			username = site.Username
		}
		return site.SetCredentials(server.Credentials{Username: username, Password: password})
	}, false, out)
}

func resetWebUICredentials(ctx context.Context, out io.Writer) error {
	return changeSiteTo(ctx, func(site *server.Site) error { site.ClearCredentials(); return nil }, false, out)
}

func changeListener(ctx context.Context, out io.Writer, bind string, names []string) error {
	return changeSiteTo(ctx, func(site *server.Site) error { return site.SetListener(bind, names) }, true, out)
}

func withoutEcho(terminal *unix.Termios, read func() error) error {
	if terminal != nil {
		fd := int(os.Stdin.Fd())
		settings := *terminal
		settings.Lflag &^= unix.ECHO
		if err := unix.IoctlSetTermios(fd, unix.TCSETS, &settings); err != nil {
			return err
		}
		defer unix.IoctlSetTermios(fd, unix.TCSETS, terminal)
		interrupt := make(chan os.Signal, 1)
		done := make(chan struct{})
		signal.Notify(interrupt, os.Interrupt, syscall.SIGTERM)
		defer signal.Stop(interrupt)
		defer close(done)
		go func() {
			select {
			case <-interrupt:
				_ = unix.IoctlSetTermios(fd, unix.TCSETS, terminal)
				os.Exit(130)
			case <-done:
			}
		}()
	}

	return read()
}

func promptPassword(input *bufio.Scanner, terminal *unix.Termios) (string, error) {
	var password string
	err := withoutEcho(terminal, func() error {
		t := menuTranslation()
		fmt.Fprint(os.Stderr, t("New WebUI password: "))
		if !input.Scan() {
			return errors.New("password input was cancelled")
		}
		password = input.Text()
		fmt.Fprint(os.Stderr, "\n", t("Confirm new password: "))
		if !input.Scan() {
			return errors.New("password confirmation was cancelled")
		}
		fmt.Fprintln(os.Stderr)
		if password != input.Text() {
			return errors.New("the new passwords do not match")
		}

		return nil
	})
	if err != nil {
		return "", err
	}
	return password, nil
}

func changeSiteTo(ctx context.Context, editSite func(*server.Site) error, allowUninitialized bool, out io.Writer) error {
	lock, err := manager.Lock()
	if err != nil {
		return err
	}
	defer change.Notify(change.State)
	defer lock.Close()
	if err := manager.CheckMaintenance(); err != nil {
		return err
	}
	file := filepath.Join(manager.ConfigDir, "host.json")
	previous, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) && allowUninitialized {
		mode, err := manager.ReadCLIMode()
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if mode.WebUI {
			return errors.New("WebUI settings are missing")
		}
		site := server.Site{Bind: mode.Bind}
		if err := editSite(&site); err != nil {
			return err
		}
		mode.Bind = site.Bind
		return manager.SaveCLIMode(mode)
	}
	if err != nil {
		return err
	}
	var site server.Site
	if err := json.Unmarshal(previous, &site); err != nil {
		return err
	}
	before := site
	if err := editSite(&site); err != nil {
		return err
	}
	enabled := manager.WebUIEnabled()
	if enabled {
		if err := checkWebUIBindChange(before, site, true); err != nil {
			return err
		}
	}
	if err := replaceWebUISite(file, site); err != nil {
		return err
	}
	if !enabled {
		return nil
	}
	err = startWebUI(ctx, "restart")
	if err != nil {
		if rollback := store.Replace(file, previous); rollback != nil {
			return errors.Join(err, rollback)
		}
		rollback, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
		defer cancel()
		return errors.Join(err, startWebUI(rollback, "restart"))
	}
	return printSiteURLTo(out, site)
}

func checkWebUIBindChange(before, after server.Site, running bool) error {
	_, oldPort, _ := net.SplitHostPort(before.Bind)
	_, newPort, _ := net.SplitHostPort(after.Bind)
	panel, _ := before.PanelBind()
	_, panelPort, _ := net.SplitHostPort(panel)
	if newPort == oldPort {
		return nil
	}
	if running && newPort == panelPort {
		return server.CheckListenerPort(after.Bind)
	}
	return server.CheckListener(after.Bind)
}

func replaceWebUISite(file string, site server.Site) error {
	data, err := json.Marshal(site)
	if err != nil {
		return err
	}
	return store.Replace(file, append(data, '\n'))
}

func printSiteURL(site server.Site) error {
	return printSiteURLTo(os.Stdout, site)
}

func printSiteURLTo(out io.Writer, site server.Site) error {
	authority, _, err := site.Access()
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "http://"+authority+"/")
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
	if err := site.Validate(); err != nil {
		return err
	}
	web := server.Web{
		Site: site, Version: version, Platform: platform.Label(), Files: assets.Frontend(),
		Worker: workerClient(),
	}
	panelBind, err := site.PanelBind()
	if err == nil {
		var panel net.Listener
		panel, err = net.Listen("tcp", panelBind)
		if err == nil {
			defer panel.Close()
			_, web.PanelPort, _ = net.SplitHostPort(panel.Addr().String())
			panelServer := http.Server{Handler: web.PanelHandler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 40 * time.Second, MaxHeaderBytes: 32 << 10}
			defer panelServer.Close()
			go func() {
				if err := panelServer.Serve(panel); err != nil && !errors.Is(err, http.ErrServerClosed) {
					log.Printf("dashboard listener: %v", err)
				}
			}()
		}
	}
	if err != nil {
		log.Printf("dashboard listener unavailable (%v); set panelPort in host.json to a free unprivileged port", err)
	}
	listener := http.Server{
		Addr: site.Bind, Handler: web.Handler(),
		ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 40 * time.Second, MaxHeaderBytes: 32 << 10,
	}
	return listener.ListenAndServe()
}

// Package restoration can restart the worker. Launch it in a separate unit/session.
func dispatchAppRecovery() error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	if platform.Debian() {
		return exec.Command("/usr/bin/systemd-run", "--quiet", "--collect", "--unit=sing-man-finish-update", executable, "apply-update", "app").Run()
	}
	recovery := exec.Command(executable, "apply-update", "app")
	recovery.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := recovery.Start(); err != nil {
		return err
	}
	go recovery.Wait()
	return nil
}

func worker() error {
	for _, dir := range []string{manager.RunDir, manager.StateDir, manager.ConfigDir} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
	}
	if err := manager.Recover(dispatchAppRecovery); err != nil && !manager.IsBusy(err) {
		log.Printf("transaction recovery: %v", err)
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
	routes := http.NewServeMux()
	routes.Handle("/", app.Handler())
	routes.HandleFunc("POST /setup-credentials", func(w http.ResponseWriter, r *http.Request) {
		credentials, ok := server.ReadCredentials(w, r)
		if !ok {
			return
		}
		if err := server.ValidateCredentials(credentials); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		lock, err := manager.Lock()
		if err != nil {
			http.Error(w, "device busy", http.StatusServiceUnavailable)
			return
		}
		defer lock.Close()
		if err := manager.CheckMaintenance(); err != nil {
			http.Error(w, "device busy", http.StatusServiceUnavailable)
			return
		}
		site, err := server.InitializeCredentials(filepath.Join(manager.ConfigDir, "host.json"), credentials)
		w.Header().Set("Content-Type", "application/json")
		if errors.Is(err, server.ErrCredentialsExist) {
			w.WriteHeader(http.StatusConflict)
		} else if err != nil {
			http.Error(w, "could not initialize WebUI credentials", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(site)
	})
	httpd := http.Server{
		Handler: routes, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 40 * time.Second,
		MaxHeaderBytes: 16 << 10,
	}
	return httpd.Serve(listener)
}
