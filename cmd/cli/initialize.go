package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Leovikii/sing-man/internal/change"
	"github.com/Leovikii/sing-man/internal/manager"
	"github.com/Leovikii/sing-man/internal/platform"
	"github.com/Leovikii/sing-man/internal/server"
	"github.com/Leovikii/sing-man/internal/store"
)

func initialize(args []string) error {
	options := commandFlags("init")
	web := options.Bool("webui", !platform.Debian(), "enable the management WebUI")
	names := options.String("names", "", "allowed management host names")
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
		mode, err := manager.ReadCLIMode()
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
	var extra []string
	if *names != "" {
		if !*web {
			return errors.New("--names requires an enabled WebUI")
		}
		extra = strings.Split(*names, ",")
	}
	if err := configureWebUITo(ctx, *web, *bind, credentials, os.Stdout, extra...); err != nil {
		return err
	}
	if first {
		checkExistingCore(ctx)
	}
	return nil
}

func initialized() bool {
	_, err := manager.ReadCLIMode()
	return err == nil
}

func checkExistingCore(ctx context.Context) {
	if err := manager.UpdateExistingCore(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}

func configureWebUI(ctx context.Context, enabled bool, bind string, credentials *server.Credentials) error {
	return configureWebUITo(ctx, enabled, bind, credentials, os.Stdout)
}

func configureWebUITo(ctx context.Context, enabled bool, bind string, credentials *server.Credentials, out io.Writer, names ...string) error {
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
	previous, err := manager.ReadCLIMode()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !enabled {
		if bind != "" {
			var site server.Site
			if err := site.SetListener(bind, names); err != nil {
				return err
			}
		}
		if bind == "" {
			bind = previous.Bind
		}
		if err == nil && previous.WebUI {
			if err := manager.ApplyWebUIModeLocked(ctx, false); err != nil {
				return err
			}
			restore := func(operation error) error {
				rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
				defer cancel()
				return errors.Join(operation, manager.ApplyWebUIModeLocked(rollbackCtx, true),
					platform.PanelAction(rollbackCtx, "enable"), platform.PanelAction(rollbackCtx, "start"))
			}
			if err := platform.PanelAction(ctx, "stop"); err != nil {
				return restore(err)
			}
			if err := platform.PanelAction(ctx, "disable"); err != nil {
				return restore(err)
			}
			if err := manager.SaveCLIMode(manager.CLIMode{Bind: bind}); err != nil {
				return restore(err)
			}
			return nil
		}
		return manager.SaveCLIMode(manager.CLIMode{Bind: bind})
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
		if err := server.Setup(manager.ConfigDir, bind, credentials, names, gid); err != nil {
			return err
		}
		created = true
		site, err = store.Read[server.Site](file)
	}
	if err != nil {
		return err
	}
	listenerChanged := !created && (bind != "" && site.Bind != bind || len(names) > 0)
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
		before := site
		if bind == "" {
			bind = site.Bind
		}
		if err := site.SetListener(bind, names); err != nil {
			return err
		}
		if err := checkWebUIBindChange(before, site, previous.WebUI); err != nil {
			return err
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
		err = manager.SaveCLIMode(manager.CLIMode{WebUI: true})
	}
	if err != nil {
		rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
		defer cancel()
		if changed {
			rollback := store.Replace(file, saved)
			if rollback == nil && previous.WebUI {
				rollback = startWebUI(rollbackCtx, "restart")
			}
			err = errors.Join(err, rollback)
		}
		if !previous.WebUI {
			if reconciledOverrides {
				err = errors.Join(err, manager.ApplyWebUIModeLocked(rollbackCtx, false))
			}
			err = errors.Join(err, platform.PanelAction(rollbackCtx, "stop"), platform.PanelAction(rollbackCtx, "disable"))
		}
		if created {
			err = removeNewSiteFiles(err, []string{file})
		}
		return err
	}
	return printWebUIAccess(out, site, menuTranslation())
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
	message := t("WebUI credentials already exist. Reset them with 'sing-man webui passwd'.")
	if site.NeedsSetup() {
		message = t("Open the WebUI to set your administrator username and password.")
	}
	if _, err := fmt.Fprintf(out, "\n%s\n%s\n", fmt.Sprintf(t("WebUI address: %s"), "http://"+authority+"/"), strings.TrimSuffix(message, "\n")); err != nil {
		return fmt.Errorf("could not display WebUI access details. Reset the password with 'sing-man webui passwd': %w", err)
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
