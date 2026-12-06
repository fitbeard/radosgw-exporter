# syntax=docker/dockerfile:1

# ---- build stage ----
FROM --platform=$BUILDPLATFORM golang:1.27 AS build
WORKDIR /src

ARG TARGETOS=linux
ARG TARGETARCH
ARG VERSION=dev
ARG COMMIT=none
ARG DATE=unknown

# Cache modules first.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
# go-ceph rgw/admin is pure Go: no cgo/librados needed. Cross-compile natively
# on BUILDPLATFORM to avoid slow QEMU emulation on arm64/amd64 multi-arch builds.
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath \
    -ldflags="-s -w -X github.com/fitbeard/radosgw-exporter/internal/buildinfo.Version=${VERSION} -X github.com/fitbeard/radosgw-exporter/internal/buildinfo.Commit=${COMMIT} -X github.com/fitbeard/radosgw-exporter/internal/buildinfo.Date=${DATE}" \
    -o /out/radosgw-exporter ./cmd/radosgw-exporter

# ---- runtime stage ----
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/radosgw-exporter /usr/bin/radosgw-exporter
EXPOSE 9242
USER nonroot:nonroot
ENTRYPOINT ["/usr/bin/radosgw-exporter"]
