# syntax=docker/dockerfile:1

# ---- build stage ----
FROM golang:1.27 AS build
WORKDIR /src

# Cache modules first.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
# go-ceph rgw/admin is pure Go: no cgo/librados needed.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/radosgw-exporter ./cmd/radosgw-exporter

# ---- runtime stage ----
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/radosgw-exporter /usr/bin/radosgw-exporter
EXPOSE 9242
USER nonroot:nonroot
ENTRYPOINT ["/usr/bin/radosgw-exporter"]
