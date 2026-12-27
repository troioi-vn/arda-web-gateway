package main

import (
	"fmt"
	"log/slog"
	"os"

	"github.com/athanasius/arda-web-gateway/backend/internal/catalog"
	"github.com/athanasius/arda-web-gateway/backend/internal/state"
)

func checked(path string) (*catalog.Set, error) {
	set := catalog.Default()
	if path != "" {
		var err error
		set, err = catalog.Load(path)
		if err != nil {
			return nil, err
		}
	}
	if err := state.CheckCatalog(set); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return set, nil
}

func catalogCommand(args []string) error {
	if len(args) != 2 || args[1] == "" {
		return fmt.Errorf("usage: gateway catalog check|docs|zones FILE")
	}
	set, err := checked(args[1])
	if err != nil {
		return err
	}
	switch args[0] {
	case "check":
		fmt.Printf("%s  %s\n", set.ID(), args[1])
	case "docs", "zones":
		fmt.Print(set.Markdown(args[0] == "zones"))
	default:
		return fmt.Errorf("unknown catalog command %q", args[0])
	}
	return nil
}

func reload(store *catalog.Store, path string, logger *slog.Logger) {
	next, err := checked(path)
	if err != nil {
		logger.Error("catalog rejected", "active_id", store.Current().ID(), "error", err.Error())
		return
	}
	store.Replace(next)
	logger.Info("catalog active", "active_id", next.ID(), "file", path)
}

func runCommand() {
	if os.Args[1] == "catalog" {
		if err := catalogCommand(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	fmt.Fprintln(os.Stderr, "usage: gateway [catalog check|docs|zones FILE]")
	os.Exit(2)
}
