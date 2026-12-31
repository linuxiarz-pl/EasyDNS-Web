package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/config"
	"git.linuxiarz.pl/gru/EasyDNS-Web/internal/server"
)

var version = "0.1.7"

func main() {
	showVersion := flag.Bool("version", false, "show panel version")
	flag.Parse()
	if *showVersion {
		fmt.Printf("easydns-ui %s\n", version)
		return
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "configuration:", err)
		os.Exit(1)
	}
	server.Version = version
	svc, err := server.New(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "initialize:", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err = svc.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("server", "error", err)
		os.Exit(1)
	}
}
