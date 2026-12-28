GO ?= go
BIN := bin/hello

.PHONY: all build test vet fmt fmt-check check clean

all: check

build:
	$(GO) build -o $(BIN) ./examples/hello

test:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -w .

fmt-check:
	@files=$$(gofmt -l .); if [ -n "$$files" ]; then echo "gofmt needed:"; echo "$$files"; exit 1; fi

check: fmt-check vet test

clean:
	rm -rf bin
