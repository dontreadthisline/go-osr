package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	"wayrouter/bootstrap"
	"wayrouter/config"
)

func main() {
	cfg, err := config.Parse(flag.CommandLine, os.Args[1:], os.Getenv("OSR_DATA"))
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := bootstrap.Serve(ctx, cfg); err != nil {
		log.Fatal(err)
	}
}
