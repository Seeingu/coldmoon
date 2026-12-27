.PHONY: build build-all test race fmt cli-smoke bench fuzz-smoke

BINARY := bin/coldmoon$(shell go env GOEXE)
FUZZTIME ?= 3s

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
	printf 'var x = 1; x == null;' | $(BINARY) migrate --json --check --input-type script - >/dev/null
	$(BINARY) check --json tests/testdata/compat/esm_libs/tiny-router >/dev/null
	$(BINARY) nav symbols --json tests/testdata/compat/esm_libs/tiny-router >/dev/null

bench:
	go test -bench=. -benchmem -run='^$$' ./coldmoon

fuzz-smoke:
	go test -fuzz='^FuzzParseAndCheckJS$$' -fuzztime=$(FUZZTIME) ./coldmoon
	go test -fuzz='^FuzzParseAndCheckTS$$' -fuzztime=$(FUZZTIME) ./coldmoon
	go test -fuzz='^FuzzEngineDifferential$$' -fuzztime=$(FUZZTIME) ./coldmoon
	go test -fuzz='^FuzzStdParsers$$' -fuzztime=$(FUZZTIME) ./std
	go test -fuzz='^FuzzMigrate$$' -fuzztime=$(FUZZTIME) ./internal/migrate
