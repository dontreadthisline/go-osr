// Package bootstrap assembles the HTTP handler and owns the server lifecycle.
package bootstrap

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"wayrouter/app/services"
	"wayrouter/config"
	"wayrouter/routes"
)

// Handler is shared by the library constructors and the standalone command.
func Handler(dir, navDir string, concurrency, expansions int) (http.Handler, error) {
	s, err := services.Open(dir, navDir, concurrency, expansions)
	if err != nil {
		return nil, err
	}
	return routes.Web(s), nil
}

func Serve(ctx context.Context, c config.Config) error {
	h, err := Handler(c.Data, c.Nav, c.Concurrency, c.Expansions)
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr: c.Listen, Handler: h,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 35 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384,
	}
	log.Printf("serving go-osr at %s", c.Listen)
	stopped := make(chan error, 1)
	go func() { stopped <- server.ListenAndServe() }()
	select {
	case err := <-stopped:
		return err
	case <-ctx.Done():
		drain, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		if err := server.Shutdown(drain); err != nil {
			return err
		}
		if err := <-stopped; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}
