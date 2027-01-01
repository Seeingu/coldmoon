.PHONY: build build-all vet test race fmt fmt-check cli-smoke verify bench fuzz-smoke

BINARY := bin/coldmoon$(shell go env GOEXE)
FUZZTIME ?= 3s

build:
	mkdir -p bin
	go build -o $(BINARY) .

build-all: build

vet:
	go vet ./...

test:
	go test ./...

race:
	go test -race ./...

fmt:
	gofumpt -w -l .

fmt-check:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "unformatted Go files:"; echo "$$out"; exit 1; fi

cli-smoke: build
	$(BINARY) --version
	$(BINARY) --describe >/dev/null
	$(BINARY) --json --ts -p 'const n: number = 42; n'
	$(BINARY) check --json tests/testdata/compat/esm_libs/tiny-router >/dev/null
	$(BINARY) nav symbols --json tests/testdata/compat/esm_libs/tiny-router >/dev/null

verify: fmt-check vet race cli-smoke

bench:
	go test -bench=. -benchmem -run='^$$' ./coldmoon

fuzz-smoke:
	go test -fuzz='^FuzzParseAndCheckJS$$' -fuzztime=$(FUZZTIME) ./coldmoon
	go test -fuzz='^FuzzParseAndCheckTS$$' -fuzztime=$(FUZZTIME) ./coldmoon
	go test -fuzz='^FuzzEngineDifferential$$' -fuzztime=$(FUZZTIME) ./coldmoon
	go test -fuzz='^FuzzStdParsers$$' -fuzztime=$(FUZZTIME) ./std
	go test -fuzz='^FuzzMigrate$$' -fuzztime=$(FUZZTIME) ./internal/migrate
