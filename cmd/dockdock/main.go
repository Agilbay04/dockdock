package main

import (
	"context"
	"dockdock/internal/app"
	"github.com/charmbracelet/x/term"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	code := app.RunCLI(ctx, os.Args[1:], os.Stdout, os.Stderr, term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd()), app.OpenDocker)
	cancel()
	os.Exit(code)
}
