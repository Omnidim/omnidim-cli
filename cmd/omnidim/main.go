package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/Omnidim/omnidim-cli/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGQUIT)
	code := cli.Run(ctx, os.Args[1:], cli.SystemStreams())
	stop()
	os.Exit(code)
}
