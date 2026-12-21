package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
	_ "time/tzdata" // The Android timezone files may live in a system module.

	"github.com/rock-lab/fedlite/internal/config"
	"github.com/rock-lab/fedlite/internal/gitauth"
	"github.com/rock-lab/fedlite/internal/memory"
	"github.com/rock-lab/fedlite/internal/tools"
)

func main() {
	if filepath.Base(os.Args[0]) == displayPipeCommand {
		if len(os.Args) != 1 {
			fmt.Fprintln(os.Stderr, "usage: command | federaide-show-image")
			os.Exit(2)
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		workspace, err := displayPipeWorkspace()
		if err == nil {
			err = runDisplayPipe(ctx, workspace, os.Stdin, os.Stdout)
		}
		stop()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--convert-embedding-model" {
		os.Exit(memory.RunEmbeddingConversionWorker(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "--git-askpass-client" {
		os.Exit(gitauth.RunAskpassClient(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "--render-pdf" {
		os.Exit(tools.RunPDFRenderWorker(os.Args[2:]))
	}
	if len(os.Args) == 2 && os.Args[1] == "--mobile-display-mcp" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := runMobileDisplayMCP(ctx); err != nil {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) != 1 {
		os.Exit(2)
	}
	// Go defaults to UTC on Android. The launcher supplies the device's zone.
	if zone := os.Getenv("TZ"); zone != "" {
		if local, err := time.LoadLocation(zone); err == nil {
			time.Local = local
		}
	}

	config.SetDisableOSKeychain(true)
	config.SetDefaultEmbeddingProvider("local")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serve(ctx, os.Stdin, os.Stdout); err != nil {
		os.Exit(1)
	}
}
