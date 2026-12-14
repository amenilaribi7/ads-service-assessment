# Build stage: the compiler and the sources stay here and never reach the image that runs.
FROM golang:1.26-alpine AS build

WORKDIR /src

# The dependencies come first, so that this layer is rebuilt only when go.mod or go.sum change.
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ads-api ./ads/internal/cmd/ads-api

# Run stage: a static binary on a minimal base, running as an unprivileged user.
FROM alpine:3.20

RUN adduser -D -u 10001 app
COPY --from=build /out/ads-api /usr/local/bin/ads-api

USER app

ENTRYPOINT ["ads-api"]
