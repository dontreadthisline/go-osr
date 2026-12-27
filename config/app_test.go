package config

import (
	"flag"
	"testing"
)

func TestParse(t *testing.T) {
	parse := func(data string, args ...string) (Config, error) {
		return Parse(flag.NewFlagSet("go-osr", flag.ContinueOnError), args, data)
	}
	if _, err := parse(""); err == nil {
		t.Fatal("expected missing extract error")
	}
	c, err := parse("from-env")
	if err != nil || c != (Config{Data: "from-env", Listen: "localhost:8401", Concurrency: 4, Expansions: 250000}) {
		t.Fatal(c, err)
	}
	c, err = parse("from-env", "-data", "override", "-nav", "signs", "-listen", "localhost:0", "-concurrency", "1", "-expansions", "42")
	if err != nil || c != (Config{Data: "override", Nav: "signs", Listen: "localhost:0", Concurrency: 1, Expansions: 42}) {
		t.Fatal(c, err)
	}
}
