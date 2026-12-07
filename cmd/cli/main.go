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
		if len(os.Args) > 1 && os.Args[1] == "install-core" && errors.Is(err, syscall.ENOSPC) {
			os.Exit(28)
		}
		os.Exit(1)
	}
}

var commands = [...]struct{ name, arguments, description string }{
	{"init", " [--webui=true|false] [--bind IP:PORT] [--username NAME --password-stdin]", "Initialize Sing Man or change WebUI availability"},
	{"core", " start|stop|restart|logs|enable|disable", "Manage the sing-box service"},
	{"config", " import FILE", "Validate and apply a local sing-box configuration"},
	{"override", " on|off|ports all|config|log LEVEL", "Manage overrides while the WebUI is enabled"},
	{"status", "", "Show the WebUI, worker and boot status"},
	{"start", "", "Start the WebUI and worker"},
	{"stop", "", "Stop the WebUI and worker"},
	{"restart", "", "Restart the WebUI and worker"},
	{"enable", "", "Enable startup at boot"},
	{"disable", "", "Disable startup at boot"},
	{"health", " [--url]", "Check that the WebUI is ready"},
	{"version", "", "Show the installed version"},
	{"setup", " [--bind IP:PORT] [--names NAMES] [--username NAME]", "Initialize the WebUI, optionally reading the password from stdin"},
	{"passwd", " [--username NAME | --reset]", "Change or reset WebUI credentials"},
	{"listen", " --bind IP:PORT [--names NAMES]", "Change the WebUI address"},
	{"update", " app VERSION", "Update Sing Man to a published version"},
	{"update-status", " app|core", "Show the last update task and result"},
	{"uninstall", "", "Uninstall Sing Man"},
	{"recover-app", "", "Recover an interrupted update"},
	{"install-core", " [--preview] [--direct] [--upgrade]", "Install or update sing-box"},
	{"uninstall-core", " [--direct]", "Remove managed sing-box and retain its configuration"},
	{"recover-core", "", "Recover an interrupted core or configuration operation"},
	{"apply-update", " TARGET TASK-ID", ""},
	{"serve", "", ""}, {"worker", "", ""}, {"boot", "", ""}, {"prepare-uninstall", "", ""},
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
	if len(args) == 1 && helpFlag(args[0]) {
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
	case "init":
		return initialize(args[1:])
	case "config":
		if len(args) != 3 || args[1] != "import" {
			return errors.New(usage)
		}
		return (manager.Manager{Version: version}).ImportLocal(context.Background(), filepath.Base(args[2]), args[2])
	case "core":
		if len(args) != 2 {
			return errors.New(usage)
		}
		ctx := context.Background()
		switch args[1] {
		case "logs":
			for _, line := range manager.Logs(ctx) {
				fmt.Println(line)
			}
			return nil
		case "start", "stop", "restart":
			return (manager.Manager{Version: version}).RunLocal(ctx, args[1], "")
		case "enable", "disable":
			return (manager.Manager{Version: version}).RunLocal(ctx, "setCoreBoot", args[1])
		default:
			return errors.New(usage)
		}
	case "override":
		m := manager.Manager{Version: version}
		ctx := context.Background()
		if len(args) == 2 && (args[1] == "on" || args[1] == "off") {
			return m.RunLocal(ctx, "setConfigOverrides", args[1])
		}
		if len(args) == 3 {
			switch args[1] {
			case "ports":
				return m.RunLocal(ctx, "mode", args[2])
			case "log":
				level := args[2]
				if level == "default" {
					level = ""
				}
				return m.RunLocal(ctx, "setLogLevel", level)
			}
		}
		return errors.New(usage)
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
	case "prepare-uninstall":
		return manager.PrepareUninstall(context.Background())
	case "uninstall":
		if os.Geteuid() != 0 {
			return errors.New("run uninstall as root")
		}
		return manager.Uninstall(context.Background())
	case "recover-app":
		return manager.RecoverApp(context.Background())
	case "recover-core":
		if os.Geteuid() != 0 {
			return errors.New("run recover-core as root")
		}
		return manager.Recover(context.Background())
	case "uninstall-core":
		if os.Geteuid() != 0 {
			return errors.New("run uninstall-core as root")
		}
		if len(args) > 2 || (len(args) == 2 && args[1] != "--direct") {
			return errors.New(usage)
		}
		_, direct := manager.UpdateOptions("core")
		return manager.UninstallCore(context.Background(), direct || len(args) == 2)
	case "install-core":
		if os.Geteuid() != 0 {
			return errors.New("run install-core as root")
		}
		options := flag.NewFlagSet("install-core", flag.ContinueOnError)
		defaultPreview, defaultDirect := manager.UpdateOptions("core")
		preview := options.Bool("preview", defaultPreview, "include preview core packages")
		direct := options.Bool("direct", defaultDirect, "download directly from GitHub")
		upgrade := options.Bool("upgrade", false, "update to the latest eligible package if newer")
		if err := options.Parse(args[1:]); err != nil {
			return err
		}
		if options.NArg() != 0 {
			return errors.New(usage)
		}
		return manager.InstallCore(context.Background(), *direct, *preview, *upgrade)
	case "apply-update":
		if len(args) != 3 {
			return errors.New(usage)
		}
		return manager.RunUpdate(context.Background(), args[1], args[2], version)
	case "update":
		if len(args) != 3 || args[1] != "app" || strings.HasPrefix(args[2], "-") {
			return errors.New(usage)
		}
		if err := manager.RequestAppUpdate(version, args[2]); err != nil {
			return err
		}
		fmt.Println("Application update requested. Run 'sing-man update-status app' for the result.")
		return nil
	case "update-status":
		if len(args) != 2 || (args[1] != "app" && args[1] != "core") {
			return errors.New(usage)
		}
		if os.Geteuid() != 0 {
			return errors.New("run update-status as root")
		}
		return manager.WriteUpdateStatus(os.Stdout, args[1])
	case "setup":
		options := flag.NewFlagSet("setup", flag.ContinueOnError)
		options.SetOutput(io.Discard)
		bind := options.String("bind", server.DefaultBind, "")
		names := options.String("names", "", "")
		username := options.String("username", "", "")
		if err := options.Parse(args[1:]); err != nil {
			return fmt.Errorf("%w\n%s", err, usage)
		}
		if options.NArg() != 0 {
			return fmt.Errorf("unexpected argument %q\n%s", options.Arg(0), usage)
		}
		if os.Geteuid() != 0 {
			return errors.New("run setup as root")
		}
		var credentials *server.Credentials
		if *username != "" {
			password, err := readPassword()
			if err != nil {
				return err
			}
			credentials = &server.Credentials{Username: *username, Password: password}
		}
		lock, err := manager.Lock()
		if err != nil {
			return err
		}
		defer lock.Close()
		if err := manager.CheckMaintenance(); err != nil {
			return err
		}
		account, err := user.Lookup("sing-man")
		if err != nil {
			return err
		}
		gid, err := strconv.Atoi(account.Gid)
		if err != nil {
			return err
		}
		var extra []string
		if *names != "" {
			extra = strings.Split(*names, ",")
		}
		return server.Setup(manager.ConfigDir, *bind, credentials, extra, gid)
	case "passwd":
		if os.Geteuid() != 0 {
			return errors.New("run passwd as root")
		}
		options := flag.NewFlagSet("passwd", flag.ContinueOnError)
		options.SetOutput(io.Discard)
		username := options.String("username", "", "new WebUI administrator username")
		reset := options.Bool("reset", false, "clear WebUI credentials and allow first-time setup")
		const passwdUsage = "usage: sing-man passwd [--username NAME | --reset]"
		if err := options.Parse(args[1:]); err != nil || options.NArg() != 0 {
			return errors.New(passwdUsage)
		}
		usernameProvided := false
		options.Visit(func(option *flag.Flag) { usernameProvided = usernameProvided || option.Name == "username" })
		if *reset && usernameProvided {
			return errors.New(passwdUsage)
		}
		if *reset {
			return resetWebUICredentials()
		}
		password, err := readPassword()
		if err != nil {
			return err
		}
		return changeWebUICredentials(*username, password)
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
		return changeListener(*bind, extra)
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
	if (action == "start" || action == "restart" || action == "enable") && !manager.WebUIEnabled() {
		return errors.New("WebUI is disabled. Run 'sing-man init --webui=true' to enable it")
	}
	if action == "start" || action == "restart" {
		if _, err := os.Stat(filepath.Join(manager.ConfigDir, "host.json")); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return errors.New("WebUI is not initialized. Run 'sing-man setup -h'")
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

func changeWebUICredentials(username, password string) error {
	return changeSite(func(site *server.Site) error {
		if username == "" {
			username = site.Username
		}
		return site.SetCredentials(server.Credentials{Username: username, Password: password})
	}, false)
}

func resetWebUICredentials() error {
	return changeSite(func(site *server.Site) error { site.ClearCredentials(); return nil }, false)
}

func changeListener(bind string, names []string) error {
	return changeSite(func(site *server.Site) error { return site.SetListener(bind, names) }, true)
}

func promptPassword(input *bufio.Scanner, terminal *unix.Termios) (string, error) {
	if terminal != nil {
		fd := int(os.Stdin.Fd())
		settings := *terminal
		settings.Lflag &^= unix.ECHO
		if err := unix.IoctlSetTermios(fd, unix.TCSETS, &settings); err != nil {
			return "", err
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
	t := menuTranslation()
	fmt.Fprint(os.Stderr, t("New WebUI password: "))
	if !input.Scan() {
		return "", errors.New("password input was cancelled")
	}
	password := input.Text()
	fmt.Fprint(os.Stderr, "\n", t("Confirm new password: "))
	if !input.Scan() {
		return "", errors.New("password confirmation was cancelled")
	}
	fmt.Fprintln(os.Stderr)
	if password != input.Text() {
		return "", errors.New("the new passwords do not match")
	}
	return password, nil
}

func changeSite(change func(*server.Site) error, allowUninitialized bool) error {
	return changeSiteTo(context.Background(), change, allowUninitialized, os.Stdout)
}

func changeSiteTo(ctx context.Context, change func(*server.Site) error, allowUninitialized bool, out io.Writer) error {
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
	if errors.Is(err, os.ErrNotExist) && allowUninitialized {
		mode, err := store.Read[manager.CLIMode](manager.CLIModePath)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if mode.WebUI {
			return errors.New("WebUI settings are missing")
		}
		site := server.Site{Bind: mode.Bind}
		if err := change(&site); err != nil {
			return err
		}
		mode.Bind = site.Bind
		return store.WriteJSON(manager.CLIModePath, mode)
	}
	if err != nil {
		return err
	}
	var site server.Site
	if err := json.Unmarshal(previous, &site); err != nil {
		return err
	}
	before := site
	if err := change(&site); err != nil {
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

func worker() error {
	for _, dir := range []string{manager.RunDir, manager.StateDir, manager.ConfigDir} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
	}
	recoverErr := manager.Recover(context.Background())
	if recoverErr != nil {
		log.Printf("transaction recovery: %v", recoverErr)
	}
	if _, err := os.Stat(manager.StateDir + "/app.pending"); err == nil && !manager.IsBusy(recoverErr) {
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
