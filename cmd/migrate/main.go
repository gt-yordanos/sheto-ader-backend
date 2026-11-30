package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/shetoader/backend/internal/platform/config"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	command := "up"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}

	db, err := sql.Open("pgx", cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() {
		_ = db.Close()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("ping database: %w", err)
	}

	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("set goose dialect: %w", err)
	}
	goose.SetVerbose(false)

	switch command {
	case "up":
		if err := goose.Up(db, cfg.MigrationsDir); err != nil {
			return fmt.Errorf("goose up: %w", err)
		}
		return runRiver(ctx, cfg.DatabaseURL, "up")
	case "down":
		if err := runRiver(ctx, cfg.DatabaseURL, "down"); err != nil {
			return err
		}
		if err := goose.Down(db, cfg.MigrationsDir); err != nil {
			return fmt.Errorf("goose down: %w", err)
		}
		return nil
	case "status":
		if err := goose.Status(db, cfg.MigrationsDir); err != nil {
			return fmt.Errorf("goose status: %w", err)
		}
		return nil
	default:
		return fmt.Errorf("unknown migrate command %q; use up, down or status", command)
	}
}

func runRiver(ctx context.Context, databaseURL string, direction string) error {
	binary, err := exec.LookPath("river")
	if err != nil {
		return fmt.Errorf("river cli not found: %w", err)
	}

	args := []string{"migrate-up", "--line", "main", "--database-url", databaseURL}
	if direction == "down" {
		args = []string{"migrate-down", "--line", "main", "--database-url", databaseURL, "--max-steps", "10"}
	}

	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("river migrate %s: %w", direction, err)
	}
	return nil
}
