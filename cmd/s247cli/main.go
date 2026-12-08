// Command s247cli is a Site24x7 CLI for AI agents and people.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/Austinjayaraj/s247Cli/internal/cli"
)

func main() { os.Exit(run()) }

func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return cli.Execute(ctx, nil, os.Args[1:])
}
