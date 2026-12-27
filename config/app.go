// Package config resolves command-line settings without global flag state.
package config

import (
	"errors"
	"flag"
)

type Config struct {
	Data, Nav, Listen       string
	Concurrency, Expansions int
}

// Parse uses OSR_DATA as the default. An explicit -data takes precedence.
func Parse(fs *flag.FlagSet, args []string, data string) (Config, error) {
	var c Config
	fs.StringVar(&c.Data, "data", data, "py-osr extract directory")
	fs.StringVar(&c.Listen, "listen", "localhost:8401", "HTTP listen address")
	fs.IntVar(&c.Concurrency, "concurrency", 4, "maximum active searches and bounding box queries")
	fs.IntVar(&c.Expansions, "expansions", 250000, "maximum expanded states per request")
	fs.StringVar(&c.Nav, "nav", "", "optional OSM navigation sidecar directory")
	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}
	if c.Data == "" {
		return Config{}, errors.New("set OSR_DATA or -data")
	}
	return c, nil
}
