# ua-shim

A one-job reverse proxy: it replaces the `User-Agent` header on every request it
forwards. That is all it does.

It exists because some OpenAI-compatible gateways refuse traffic that does not
come from a recognised coding agent, and some have dropped
`POST /v1/chat/completions` in favour of the Responses API. Routers such as
9router send their own `User-Agent` (`undici`), cannot be told to send another
one, and have no way to work around a disabled endpoint. Point the router at
ua-shim and the request goes out looking like a normal CLI client.

```
router ──► ua-shim ──► gateway
           (rewrites User-Agent)
```

## What it does not do

- It does not translate between API shapes. A Responses request stays a
  Responses request; `/v1/chat/completions` is forwarded as-is.
- It does not authenticate anything. Credentials pass through untouched.
- It is not an open forward proxy. The upstream is fixed at startup, so it
  cannot be pointed at arbitrary hosts by whoever can reach it.
- It does not log request or response bodies. Headers are not logged either.

## Install

### Docker (recommended)

```bash
docker run -d --name ua-shim --restart unless-stopped \
  -p 8899:8899 \
  -e UA_SHIM_UPSTREAM=https://api.example.com/v1 \
  -e UA_SHIM_PRESET=codex \
  ghcr.io/ftuizi/ua-shim:latest
```

### Binary

Download the archive for your platform from
[releases](https://github.com/ftuizi/ua-shim/releases), verify it against
`SHA256SUMS`, then:

```bash
./ua-shim -upstream https://api.example.com/v1 -preset codex
```

### Build from source

Requires Go 1.22+.

```bash
git clone https://github.com/ftuizi/ua-shim
cd ua-shim
make build          # or: go build -o ua-shim .
make dist           # cross-compile every supported platform
```

## Usage

```
ua-shim [flags]

  -listen string        address to listen on (default ":8899")
  -upstream string      upstream base URL, e.g. https://api.example.com/v1
  -user-agent string    exact User-Agent to send upstream
  -preset string        named User-Agent preset, see below
  -verbose              log every request ("METHOD /path")
```

Every flag has an environment variable, which is what the container uses:
`UA_SHIM_LISTEN`, `UA_SHIM_UPSTREAM`, `UA_SHIM_USER_AGENT`, `UA_SHIM_PRESET`,
`UA_SHIM_VERBOSE=1`.

`-user-agent` wins over `-preset`. Presets are plain strings, nothing is
downloadable at runtime:

| Preset | User-Agent sent |
| --- | --- |
| `codex` | `codex_cli_rs/0.60.0` |
| `opencode` | `opencode/1.0.0` |
| `hermes` | `hermes-agent/1.0` |
| `claude` | `claude-cli/2.0.0` |

If a gateway requires a specific string not listed here, pass it literally with
`-user-agent`.

### Pointing 9router at it

9router runs in Docker, so the two need to share a network. The upstream base
URL is whatever the gateway's `/v1` is; the connection in 9router is set to:

| Field | Value |
| --- | --- |
| Base URL | `http://ua-shim:8899/v1` |
| API type | Responses |
| API key | your gateway key (forwarded unchanged) |

See [`compose.example.yml`](compose.example.yml) for a network setup, and
[`docs/9router.md`](docs/9router.md) for the full walkthrough.

### Behind a second host

One instance serves one upstream. For a second gateway, run a second container
on a different port (`-p 8898:8899`) and a different `UA_SHIM_UPSTREAM`.

## How it works

`net/http/httputil.ReverseProxy` from the Go standard library does the hard
parts — hop-by-hop header stripping, `Content-Length` handling, chunked bodies,
and flushing streamed responses. ua-shim adds three things on top:

1. `Rewrite` sets the upstream URL and calls `Header.Set("User-Agent", …)`.
   `Set`, not `Add`: two `User-Agent` headers make some nginx front-ends answer
   `400 Bad Request`.
2. `FlushInterval = -1`, so server-sent events (streaming model output) reach
   the client as they are produced instead of after the response completes.
3. No response-header timeout, because a model can legitimately stay silent for
   minutes while it reasons.

The whole program is under 200 lines in [`main.go`](main.go).

## Verify it works

```bash
# 1. Start it against any echo service, e.g. httpbin
docker run -d -p 8899:8899 -e UA_SHIM_UPSTREAM=https://httpbin.org \
  -e UA_SHIM_PRESET=codex ghcr.io/ftuizi/ua-shim:latest

# 2. Ask httpbin what headers arrived
curl -s http://localhost:8899/anything -H "User-Agent: undici" | grep -i user-agent
```

You should see `codex_cli_rs/0.60.0`, once.

To check streaming passes through live rather than buffered:

```bash
curl -N http://localhost:8899/stream/10
```

Lines should appear about a second apart.

## Security notes

- The proxy forwards whatever credentials the client sends. Anyone who can
  reach the port can spend your gateway quota, so keep it on an internal Docker
  network or bind it to `127.0.0.1` (`-listen 127.0.0.1:8899`).
- Rewriting the `User-Agent` changes how the request identifies itself. Whether
  the gateway's terms allow that is between you and the gateway.
- The container runs as UID 65534 on a `scratch` base: no shell, no package
  manager, nothing to log into.

## Compatibility

Published for `linux/amd64`, `linux/arm64`, `linux/arm/v7`, `darwin/amd64`,
`darwin/arm64`, `windows/amd64`, `windows/arm64`. Binaries are static
(`CGO_ENABLED=0`), so they run on any distro including Alpine and OpenWrt. The
container image is built for `linux/amd64` and `linux/arm64`.

## License

MIT — see [LICENSE](LICENSE).
