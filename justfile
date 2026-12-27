# Run from the module root. CPU quotas are controlled by the parent cgroup.
set positional-arguments
export GOMAXPROCS := "1"

default: check

check: test vet

test:
    go test -p 1 -parallel 1 -count=1 ./...

vet:
    go vet -p 1 ./...

build:
    go build -p 1 ./...

serve *args:
    go run -p 1 ./cmd/go-osr "$@"

replay port="8401":
    go run -p 1 ./benchmark/api -port "$1"
