# syntax=docker/dockerfile:1
# Multi-architecture container image for WIRE.
# Build with: docker buildx build --platform linux/amd64,linux/arm64 -t wire:local .
FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS build
ARG TARGETOS=linux
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-$(go env GOARCH)} \
    go build -trimpath \
      -ldflags "-s -w -X wire/internal/model.Version=${VERSION}" \
      -o /out/wire ./cmd/wire
RUN gzip -9nc packaging/man/wire.1 > /out/wire.1.gz && chmod 0644 /out/wire.1.gz

FROM debian:bookworm-slim
ARG VERSION=dev
ARG REVISION=unknown
ARG CREATED=
LABEL org.opencontainers.image.title="WIRE" \
      org.opencontainers.image.description="Whole-system Inventory & Relationship Explorer" \
      org.opencontainers.image.source="https://github.com/phedders/WIRE" \
      org.opencontainers.image.url="https://github.com/phedders/WIRE" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}" \
      org.opencontainers.image.created="${CREATED}"
ENV LANG=C.UTF-8 \
    LC_ALL=C.UTF-8
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates \
        git \
        less \
        man-db \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /usr/share/doc/wire /usr/share/man/man1 \
    && git config --system --add safe.directory '*'
COPY --from=build /out/wire /usr/bin/wire
COPY --from=build /out/wire.1.gz /usr/share/man/man1/wire.1.gz
COPY README.md /usr/share/doc/wire/README.md
COPY internal/gui/assets/fonts/DEJAVU-LICENSE.txt /usr/share/doc/wire/DEJAVU-LICENSE.txt
ENTRYPOINT ["/usr/bin/wire"]
CMD ["help"]
