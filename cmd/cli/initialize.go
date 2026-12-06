package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Leovikii/sing-man/internal/manager"
	"github.com/Leovikii/sing-man/internal/platform"
	"github.com/Leovikii/sing-man/internal/server"
	"github.com/Leovikii/sing-man/internal/store"
)

func initialize(args []string) error {
	options := flag.NewFlagSet("init", flag.ContinueOnError)
	web := options.Bool("webui", !platform.Debian(), "enable the management WebUI")
	bind := options.String("bind", "", "WebUI management IP and HTTP port (default "+server.DefaultBind+")")
	customPassword := options.Bool("password-stdin", false, "read the initial WebUI password from standard input")
	username := options.String("username", "", "initial WebUI administrator username")
	if err := options.Parse(args); err != nil {
		return err
	}
	if options.NArg() != 0 {
		return errors.New("unexpected initialization argument")
	}
	if options.NFlag() == 0 {
		mode, err := store.Read[manager.CLIMode](manager.CLIModePath)
		if !errors.Is(err, os.ErrNotExist) {
			if err != nil || !mode.WebUI {
				return err
			}
			site, err := store.Read[server.Site](filepath.Join(manager.ConfigDir, "host.json"))
			if err != nil {
				return err
			}
			return printWebUIAccess(os.Stdout, site, menuTranslation())
		}
	}
	if *customPassword && (!*web || os.Geteuid() != 0) {
		return errors.New("setting the initial password requires root and an enabled WebUI")
	}
	if *customPassword != (*username != "") {
		return errors.New("provide --username and --password-stdin together")
	}
	var credentials *server.Credentials
	if *customPassword {
		value, err := readPassword()
		if err != nil {
			return err
		}
		credentials = &server.Credentials{Username: *username, Password: value}
	}
	ctx := context.Background()
	first := !initialized()
	if err := configureWebUI(ctx, *web, *bind, credentials); err != nil {
		return err
	}
	if first {
		checkExistingCore(ctx)
	}
	return nil
}

func initialized() bool {
	_, err := os.Stat(manager.CLIModePath)
	return err == nil
}

func checkExistingCore(ctx context.Context) {
	if err := manager.UpdateExistingCore(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}

func configureWebUI(ctx context.Context, enabled bool, bind string, credentials *server.Credentials) error {
	if os.Geteuid() != 0 {
		return errors.New("run Sing Man initialization as root")
	}
	lock, err := manager.Lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := manager.CheckMaintenance(); err != nil {
		return err
	}
	previous, err := store.Read[manager.CLIMode](manager.CLIModePath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !enabled {
		if bind == "" {
			bind = previous.Bind
		}
		if err == nil && previous.WebUI {
			if err := manager.ApplyWebUIModeLocked(ctx, false); err != nil {
				return err
			}
			restore := func(operation error) error {
				return errors.Join(operation, manager.ApplyWebUIModeLocked(ctx, true),
					platform.PanelAction(ctx, "enable"), platform.PanelAction(ctx, "start"))
			}
			if err := platform.PanelAction(ctx, "stop"); err != nil {
				return restore(err)
			}
			if err := platform.PanelAction(ctx, "disable"); err != nil {
				return restore(err)
			}
			if err := store.WriteJSON(manager.CLIModePath, manager.CLIMode{Bind: bind}); err != nil {
				return restore(err)
			}
			return nil
		}
		return store.WriteJSON(manager.CLIModePath, manager.CLIMode{Bind: bind})
	}

	if bind == "" {
		bind = previous.Bind
	}
	file := filepath.Join(manager.ConfigDir, "host.json")
	saved, err := os.ReadFile(file)
	var site server.Site
	if err == nil {
		if err := json.Unmarshal(saved, &site); err != nil {
			return err
		}
	}
	created := false
	if errors.Is(err, os.ErrNotExist) {
		if bind == "" {
			bind = server.DefaultBind
		}
		account, lookupErr := user.Lookup("sing-man")
		if lookupErr != nil {
			return lookupErr
		}
		gid, parseErr := strconv.Atoi(account.Gid)
		if parseErr != nil {
			return parseErr
		}
		if err := server.Setup(manager.ConfigDir, bind, credentials, nil, gid); err != nil {
			return err
		}
		created = true
		site, err = store.Read[server.Site](file)
	}
	if err != nil {
		return err
	}
	listenerChanged := !created && bind != "" && site.Bind != bind
	credentialsChanged := !created && credentials != nil
	if credentialsChanged {
		if !site.NeedsSetup() {
			return server.ErrCredentialsExist
		}
		if err := site.SetCredentials(*credentials); err != nil {
			return err
		}
	}
	if listenerChanged {
		_, oldPort, _ := net.SplitHostPort(site.Bind)
		if err := site.SetListener(bind, nil); err != nil {
			return err
		}
		_, newPort, _ := net.SplitHostPort(site.Bind)
		if oldPort != newPort {
			if err := server.CheckListener(site.Bind); err != nil {
				return err
			}
		}
	}
	changed := listenerChanged || credentialsChanged
	if changed {
		if err := replaceWebUISite(file, site); err != nil {
			return errors.Join(err, store.Replace(file, saved))
		}
	}
	action := "start"
	if !created && (changed || !previous.WebUI) {
		action = "restart"
	}
	err = startWebUI(ctx, action)
	if err == nil {
		err = platform.PanelAction(ctx, "enable")
	}
	reconciledOverrides := false
	if err == nil && !previous.WebUI {
		err = manager.ApplyWebUIModeLocked(ctx, true)
		reconciledOverrides = err == nil
	}
	if err == nil {
		err = store.WriteJSON(manager.CLIModePath, manager.CLIMode{WebUI: true})
	}
	if err != nil {
		if changed {
			rollback := store.Replace(file, saved)
			if rollback == nil && previous.WebUI {
				rollback = startWebUI(context.WithoutCancel(ctx), "restart")
			}
			err = errors.Join(err, rollback)
		}
		if !previous.WebUI {
			if reconciledOverrides {
				err = errors.Join(err, manager.ApplyWebUIModeLocked(ctx, false))
			}
			err = errors.Join(err, platform.PanelAction(ctx, "stop"), platform.PanelAction(ctx, "disable"))
		}
		if created {
			err = removeNewSiteFiles(err, []string{file})
		}
		return err
	}
	return printWebUIAccess(os.Stdout, site, menuTranslation())
}

func startWebUI(ctx context.Context, action string) error {
	if err := platform.PanelAction(ctx, action); err != nil {
		return err
	}
	return manager.WaitApp(ctx, version)
}

func printWebUIAccess(out io.Writer, site server.Site, t func(string) string) error {
	authority, _, err := site.Access()
	if err != nil {
		return err
	}
	message := t("WebUI credentials already exist. Reset them with 'sing-man passwd'.")
	if site.NeedsSetup() {
		message = t("Open the WebUI to set your administrator username and password.")
	}
	if _, err := fmt.Fprintf(out, "\n%s\n%s\n", fmt.Sprintf(t("WebUI address: %s"), "http://"+authority+"/"), strings.TrimSuffix(message, "\n")); err != nil {
		return fmt.Errorf("could not display WebUI access details. Reset the password with 'sing-man passwd': %w", err)
	}
	return nil
}

func removeNewSiteFiles(operation error, files []string) error {
	for _, path := range files {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			operation = errors.Join(operation, err)
		}
	}
	return operation
}

func interactive() error {
	if os.Geteuid() != 0 {
		return errors.New("run 'sing-man' as root, or use 'sing-man -h' to view commands")
	}
	input := bufio.NewScanner(os.Stdin)
	if _, err := store.Read[manager.CLIMode](manager.CLIModePath); errors.Is(err, os.ErrNotExist) {
		bind := currentWebUIBind()
		for {
			enabled := !platform.Debian()
			choices := "y/N"
			if enabled {
				choices = "Y/n"
			}
			fmt.Printf(menuTranslation()("Enable the WebUI on %s? [%s] "), bind, choices)
			if !input.Scan() {
				return input.Err()
			}
			switch strings.ToLower(strings.TrimSpace(input.Text())) {
			case "yes", "y":
				enabled = true
			case "no", "n":
				enabled = false
			case "":
			default:
				continue
			}
			ctx := context.Background()
			if err := configureWebUI(ctx, enabled, bind, nil); err == nil {
				checkExistingCore(ctx)
				break
			} else {
				fmt.Fprintln(os.Stderr, err)
			}
			fmt.Printf("%s [%s]: ", menuTranslation()("Bind IP and port"), bind)
			if !input.Scan() {
				return input.Err()
			}
			if address := strings.TrimSpace(input.Text()); address != "" {
				bind = address
			}
		}
	} else if err != nil {
		return err
	}
	return (console{input: input}).mainMenu()
}
