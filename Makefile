BINARY  := radosgw-exporter
PKG     := ./...
IMAGE   ?= ghcr.io/fitbeard/radosgw-exporter
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: build test vet lint run tidy docker clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BINARY) ./cmd/radosgw-exporter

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
	docker build -t $(IMAGE):$(VERSION) .

clean:
	rm -f $(BINARY)
	rm -rf dist
