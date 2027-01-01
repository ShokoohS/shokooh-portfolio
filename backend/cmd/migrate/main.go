package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/config"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/database"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/logger"
)

const usage = `usage: migrate <command> [arguments]

commands:
  up              apply every pending migration
  down <steps>    roll back the given number of migrations
  version         print the current schema version
`

func main() {
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flag.Parse()

	if err := run(flag.Args()); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return errors.New("no command given")
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := logger.New(cfg.Log, "migrate", cfg.App.Environment)

	switch args[0] {
	case "up":
		return database.MigrateUp(cfg.Postgres.DSN, log)

	case "down":
		if len(args) < 2 {
			return errors.New("down requires a step count, for example: migrate down 1")
		}
		steps, err := strconv.Atoi(args[1])
		if err != nil {
			return fmt.Errorf("invalid step count %q: %w", args[1], err)
		}
		return database.MigrateDown(cfg.Postgres.DSN, steps, log)

	case "version":
		version, dirty, err := database.SchemaVersion(cfg.Postgres.DSN)
		if err != nil {
			return err
		}
		fmt.Printf("version=%d dirty=%t\n", version, dirty)
		return nil

	default:
		fmt.Fprint(os.Stderr, usage)
		return fmt.Errorf("unknown command %q", args[0])
	}
}
