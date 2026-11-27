# Using ua-shim with 9router

9router is a local router that presents many upstream providers behind one
OpenAI-compatible endpoint. Two things in it matter here:

1. It sends its own `User-Agent` (`undici`) upstream and offers no setting to
   change it.
2. Its "OpenAI compatible" connections speak `/v1/chat/completions` by default,
   with a per-connection switch for the Responses API.

So a gateway that filters on `User-Agent`, or that has disabled
`/v1/chat/completions`, cannot be reached from 9router directly. ua-shim sits
in between.

## 1. Run ua-shim next to 9router

9router typically runs with a compose file like:

```yaml
services:
  9router:
    image: decolua/9router:latest
    container_name: 9router
    ports:
      - "20128:20128"
    volumes:
      - ./data:/app/data
```

Add ua-shim to the same file so both share the default network:

```yaml
services:
  9router:
    image: decolua/9router:latest
    container_name: 9router
    ports:
      - "20128:20128"
    volumes:
      - ./data:/app/data
    depends_on:
      - ua-shim

  ua-shim:
    image: ghcr.io/ftuizi/ua-shim:latest
    container_name: ua-shim
    restart: unless-stopped
    environment:
      UA_SHIM_UPSTREAM: https://api.example.com/v1
      UA_SHIM_PRESET: codex
```

Inside that network the proxy is reachable at `http://ua-shim:8899`. Do not
publish its port, and do not point it at `localhost` — inside a container that
is the container itself.

Verify from the 9router container:

```bash
docker exec 9router sh -c 'getent hosts ua-shim'
```

## 2. Create the connection in 9router

Add a new OpenAI-compatible provider, then:

| Field | Value |
| --- | --- |
| Name | whatever you like (`example`) |
| Base URL | `http://ua-shim:8899/v1` |
| API type | **Responses** |
| API key | your upstream key |
| Default model | a model id the upstream actually serves |

Choosing **Responses** matters. With the default (`chat`), 9router POSTs to
`/v1/chat/completions`, which a Responses-only gateway has disabled, and the
request never reaches the model.

Save, then test the connection from the 9router UI: the check goes through
ua-shim like any other request.

## 3. Use the model

Models are exposed as `<prefix>/<model>`, where the prefix is whatever you set
on the node. Test from anywhere that can reach 9router:

```bash
curl http://127.0.0.1:20128/v1/responses \
  -H "Authorization: Bearer $ROUTER_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"example/gpt-6.1-sol","input":"hello"}'
```

9router translates `/v1/chat/completions` requests to the Responses API when the
connection is set to `responses`, so clients that only speak chat-completions
keep working:

```bash
curl http://127.0.0.1:20128/v1/chat/completions \
  -H "Authorization: Bearer $ROUTER_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"example/gpt-6.1-sol","messages":[{"role":"user","content":"hello"}]}'
```

## Troubleshooting

| Symptom | Cause | Fix |
| --- | --- | --- |
| `403 client_not_allowed` | Request still has the router's UA | Check `UA_SHIM_UPSTREAM` points at the proxy, not the gateway |
| `400 Bad Request` from nginx | Duplicate `User-Agent`/`Content-Length` | Upgrade ua-shim: `Set` replaces, `Add` duplicates |
| `502` from the proxy | Upstream unreachable or wrong host | `docker logs ua-shim`, check DNS and scheme |
| `chat_completions_disabled` | Connection uses the `chat` API type | Switch the connection to `responses` |
| Connection test hangs | Router cannot resolve `ua-shim` | Both containers must share a Docker network |
| Response arrives all at once | Streaming buffered by an intermediate hop | Confirm `curl -N` through ua-shim streams; a reverse proxy in front of 9router can also buffer |
