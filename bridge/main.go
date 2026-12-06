package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/llm"
	"github.com/rock-lab/fedlite/internal/memory"
)

func main() {
	if len(os.Args) != 1 {
		os.Exit(2)
	}
	config.SetDisableOSKeychain(true)
	config.SetDefaultEmbeddingProvider("disabled")
	memory.SetLocalEmbeddingsDisabled(true)
	llm.SetPreferDeviceOAuth(true)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serve(ctx, os.Stdin, os.Stdout); err != nil {
		os.Exit(1)
	}
}
