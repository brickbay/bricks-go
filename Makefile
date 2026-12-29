GO ?= go
PORT ?= 8080

.PHONY: all build test vet fmt fmt-check check clean site site-build site-serve site-test

all: check

build:
	$(GO) build -o bin/hello ./examples/hello
	$(GO) build -o bin/subcommands ./examples/subcommands
	$(GO) build -o bin/cfg ./examples/cfg
	$(GO) build -o bin/app ./examples/app
	$(GO) build -o bin/log ./examples/log
	$(GO) build -o bin/retry ./examples/retry
	$(GO) build -o bin/circuit ./examples/circuit
	$(GO) build -o bin/ratelimit ./examples/ratelimit
	$(GO) build -o bin/cache ./examples/cache
	$(GO) build -o bin/health ./examples/health
	$(GO) build -o bin/metric ./examples/metric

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
	rm -rf bin _site

site-build:
	rm -rf _site
	mkdir -p _site
	cp -R site/. _site/
	cp assets/logo.svg _site/assets/logo.svg
	rm -f _site/site_test.go

site-serve: site-build
	python3 -m http.server $(PORT) --directory _site

site: site-serve

site-test:
	$(GO) test ./site/...
