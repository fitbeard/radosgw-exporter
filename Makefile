BINARY  := radosgw-exporter
PKG     := ./...
IMAGE   ?= ghcr.io/fitbeard/radosgw-exporter
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
LDFLAGS := -s -w \
	-X github.com/fitbeard/radosgw-exporter/internal/buildinfo.Version=$(VERSION) \
	-X github.com/fitbeard/radosgw-exporter/internal/buildinfo.Commit=$(COMMIT) \
	-X github.com/fitbeard/radosgw-exporter/internal/buildinfo.Date=$(DATE)

.PHONY: build test vet lint run tidy docker clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o $(BINARY) ./cmd/radosgw-exporter

test:
	go test -race -count=1 $(PKG)

vet:
	go vet $(PKG)

lint:
	golangci-lint run

run: build
	./$(BINARY)

tidy:
	go mod tidy

docker:
	docker build --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) --build-arg DATE=$(DATE) -t $(IMAGE):$(VERSION) .

clean:
	rm -f $(BINARY)
	rm -rf dist
