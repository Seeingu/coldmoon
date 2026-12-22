.PHONY: build build-all test race fmt cli-smoke

BINARY := bin/coldmoon$(shell go env GOEXE)

build:
	mkdir -p bin
	go build -o $(BINARY) .

build-all: build

test: coldmoon tests
	go test ./...

race: coldmoon tests
	go test -race ./...

fmt: coldmoon tests
	gofumpt -w -l .

cli-smoke: build
	$(BINARY) --version
	$(BINARY) --help
	$(BINARY) --describe >/dev/null
	$(BINARY) -e 'console.log("coldmoon cli smoke")'
	$(BINARY) --json --ts -p 'const n: number = 42; n'
