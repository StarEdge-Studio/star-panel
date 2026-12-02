VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ" 2>/dev/null || echo unknown)
LDFLAGS  = -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.buildDate=$(DATE)

.PHONY: frontend build test clean

frontend:
	cd frontend && npm ci && npm run build

build: frontend
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o star-panel ./cmd/star-panel

test:
	go test -v ./...

clean:
	rm -f star-panel star-panel.exe
	rm -rf dist/
