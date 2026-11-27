# syntax=docker/dockerfile:1

FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY *.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /ua-shim .

# scratch keeps the image to just the static binary: no shell, no libc,
# no package manager. TLS certificates come from the build stage.
FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /ua-shim /ua-shim
USER 65534:65534
EXPOSE 8899
ENTRYPOINT ["/ua-shim"]
