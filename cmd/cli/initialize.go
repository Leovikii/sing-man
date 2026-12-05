package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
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
	if err := options.Parse(args); err != nil {
		return err
	}
	if options.NArg() != 0 {
		return errors.New("unexpected initialization argument")
	}
	if options.NFlag() == 0 {
		if _, err := store.Read[manager.CLIMode](manager.CLIModePath); !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if *customPassword && (!*web || os.Geteuid() != 0) {
		return errors.New("setting the initial password requires root and an enabled WebUI")
	}
	var password *string
	if *customPassword {
		value, err := readPassword()
		if err != nil {
			return err
		}
		password = &value
	}
	return configureWebUI(context.Background(), *web, *bind, password)
}

func configureWebUI(ctx context.Context, enabled bool, bind string, customPassword *string) error {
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
			if err := store.WriteJSON(manager.CLIModePath, manager.CLIMode{Bind: previous.Bind}); err != nil {
				return restore(err)
			}
			return nil
		}
		return store.WriteJSON(manager.CLIModePath, manager.CLIMode{Bind: previous.Bind})
	}

	file := filepath.Join(manager.ConfigDir, "host.json")
	site, err := store.Read[server.Site](file)
	password := ""
	created := false
	if err == nil && customPassword != nil {
		return errors.New("WebUI credentials already exist. Use 'sing-man passwd' to replace them")
	}
	if errors.Is(err, os.ErrNotExist) {
		if bind == "" {
			bind = previous.Bind
			if bind == "" {
				bind = server.DefaultBind
			}
		}
		account, lookupErr := user.Lookup("sing-man")
		if lookupErr != nil {
			return lookupErr
		}
		gid, parseErr := strconv.Atoi(account.Gid)
		if parseErr != nil {
			return parseErr
		}
		if customPassword != nil {
			password = *customPassword
		} else {
			var secret [24]byte
			if _, err := rand.Read(secret[:]); err != nil {
				return err
			}
			password = base64.RawURLEncoding.EncodeToString(secret[:])
		}
		if err := server.Setup(manager.ConfigDir, bind, password, nil, gid); err != nil {
			return removeNewSiteFiles(err, []string{file})
		}
		created = true
		site, err = store.Read[server.Site](file)
	}
	if err != nil {
		return err
	}
	if !previous.WebUI && !created {
		if err := server.CheckListener(site.Bind); err != nil {
			return err
		}
	}
	if err = platform.PanelAction(ctx, "start"); err == nil {
		err = manager.WaitApp(ctx, version)
	}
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
	if err := printSiteURL(site); err != nil {
		return err
	}
	if created && customPassword == nil {
		if _, err := fmt.Printf(menuTranslation()("WebUI password: %s\n"), password); err != nil {
			return fmt.Errorf("could not display the initial password. Reset it with 'sing-man passwd': %w", err)
		}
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
		bind := server.DefaultBind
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
			if err := configureWebUI(context.Background(), enabled, bind, nil); err == nil {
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
