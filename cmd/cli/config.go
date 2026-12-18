package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Leovikii/sing-man/internal/manager"
	"golang.org/x/sys/unix"
)

func configCommand(args []string, usage string) error {
	if err := requireRoot(); err != nil {
		return err
	}
	m := manager.Manager{Version: version}
	ctx := context.Background()
	if args[0] == "config import" {
		if len(args) != 2 {
			return errors.New(usage)
		}
		return m.ImportLocal(ctx, filepath.Base(args[1]), args[1])
	}
	state, err := manager.LocalState()
	if err != nil {
		return err
	}
	if args[0] == "config list" {
		for _, p := range state.Profiles {
			mark := " "
			if state.ActiveProfileID == p.ID {
				mark = "*"
			}
			fmt.Printf("%s %s  %s  %q  %s\n", mark, p.ID, p.Source, p.Name, filepath.Join(manager.ConfigDir, "profiles", p.ID+".json"))
		}
		return nil
	}
	input := manager.Command{Kind: "saveProfile"}
	if args[0] != "config add" {
		if len(args) < 2 || args[0] != "config edit" && len(args) != 2 {
			return errors.New(usage)
		}
		for _, p := range state.Profiles {
			if p.ID == args[1] {
				input.ExpectedProfile = p.Metadata()
				input.ID, input.Name, input.Source, input.Address = p.ID, p.Name, p.Source, p.Address
				break
			}
		}
		if input.ID == "" {
			return errors.New("profile not found")
		}
		if args[0] == "config show" {
			raw, err := manager.ProfileContent(input.ID)
			if err != nil {
				return err
			}
			if raw == nil {
				return errors.New("configuration file is missing")
			}
			_, err = os.Stdout.Write(raw)
			return err
		}
		if kind := map[string]string{"config check": "checkProfile", "config use": "selectProfile", "config update": "update", "config remove": "removeProfile"}[args[0]]; kind != "" {
			return m.RunCommand(ctx, manager.Command{Kind: kind, ID: input.ID, ExpectedProfile: input.ExpectedProfile})
		}
		args = args[1:]
	}
	opts := commandFlags("config")

	name := opts.String("name", input.Name, "")
	source := opts.String("type", "", "")
	var file string
	var readURL bool
	if input.ID != "" {
		opts.StringVar(&file, "file", "", "")
		opts.BoolVar(&readURL, "url-stdin", false, "")
	}
	if opts.Parse(args[1:]) != nil || opts.NArg() != 0 || opts.NFlag() == 0 || strings.TrimSpace(*name) == "" {
		return errors.New(usage)
	}
	input.Name = *name
	if file != "" {
		if readURL || *source != "" {
			return errors.New(usage)
		}
		return m.SaveLocal(ctx, input, file)
	}
	if *source != "" {
		if *source != "nodes" && *source != "subscription" {
			return errors.New(usage)
		}
		input.Source = *source
	}
	if input.Source == "" || input.Source == "local" && readURL {
		return errors.New(usage)
	}
	if readURL || input.ID == "" || input.Source != "local" && input.Address == "" {
		address, err := readSubscriptionAddress()
		if err != nil {
			return err
		}
		input.Address = address
	}
	return m.RunCommand(ctx, input)
}

func readSubscriptionAddress() (string, error) {
	scanner := bufio.NewScanner(io.LimitReader(os.Stdin, 4098))
	if _, err := unix.IoctlGetTermios(int(os.Stdin.Fd()), unix.TCGETS); err == nil {
		fmt.Fprint(os.Stderr, "Subscription URL: ")
	} else if !errors.Is(err, unix.ENOTTY) {
		return "", err
	}
	if !scanner.Scan() || len(scanner.Bytes()) > 4096 {
		return "", errors.New("enter an HTTPS subscription URL")
	}
	return strings.TrimSpace(scanner.Text()), nil
}
