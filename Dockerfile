# syntax=docker/dockerfile:1

# Build on the machine's own architecture and cross-compile, so a multi-arch
# build (buildx --platform linux/amd64,linux/arm64) never tries to execute an
# amd64 toolchain as arm64.
FROM --platform=$BUILDPLATFORM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY *.go ./
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /ua-shim .

# scratch keeps the image to just the static binary: no shell, no libc,
# no package manager. TLS certificates come from the build stage.
FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /ua-shim /ua-shim
USER 65534:65534
EXPOSE 8899
ENTRYPOINT ["/ua-shim"]
