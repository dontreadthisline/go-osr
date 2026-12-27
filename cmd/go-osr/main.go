package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"wayrouter"
)

func main() {
	data := flag.String("data", os.Getenv("OSR_DATA"), "py-osr extract directory")
	addr := flag.String("listen", "localhost:8401", "HTTP listen address")
	workers := flag.Int("concurrency", 4, "maximum active searches and bounding box queries")
	limit := flag.Int("expansions", 250000, "maximum expanded states per request")
	navDir := flag.String("nav", "", "optional OSM navigation sidecar directory")
	flag.Parse()
	if *data == "" {
		log.Fatal("set OSR_DATA or -data")
	}
	h, err := wayrouter.OpenAPIWithNavigation(*data, *navDir, *workers, *limit)
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{Addr: *addr, Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan struct{})
	go func() {
		<-ctx.Done()
		drain, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		if err := server.Shutdown(drain); err != nil {
			log.Print(err)
		}
		close(done)
	}()
	log.Printf("serving go-osr at %s", *addr)
	if err = server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-done
}
