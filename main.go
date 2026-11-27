// Command ua-shim is a small reverse proxy that rewrites the User-Agent header
// on the way upstream.
//
// Some OpenAI-compatible gateways reject requests unless they come from a known
// coding agent ("client_not_allowed"), and some have dropped
// /v1/chat/completions in favour of /v1/responses. Routers such as 9router send
// their own User-Agent and cannot be told otherwise, so those gateways are
// unreachable from them. Point the router at ua-shim instead.
package main

import (
	"crypto/tls"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"time"
)

// presets maps a short name to a User-Agent that gateways commonly accept.
// Values are ordinary client identifiers, not secrets.
var presets = map[string]string{
	"codex":    "codex_cli_rs/0.60.0",
	"opencode": "opencode/1.0.0",
	"hermes":   "hermes-agent/1.0",
	"claude":   "claude-cli/2.0.0",
}

type config struct {
	listen    string
	upstream  string
	userAgent string
	verbose   bool
}

func main() {
	cfg, err := parseArgs(os.Args[1:], os.Getenv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ua-shim: %v\n\n", err)
		flag.PrintDefaults()
		os.Exit(2)
	}

	target, err := url.Parse(cfg.upstream)
	if err != nil {
		log.Fatalf("ua-shim: invalid upstream: %v", err)
	}

	handler, err := newProxy(target, cfg.userAgent, cfg.verbose)
	if err != nil {
		log.Fatalf("ua-shim: %v", err)
	}

	server := &http.Server{
		Addr:              cfg.listen,
		Handler:           handler,
		ReadHeaderTimeout: 30 * time.Second, // guards against slow-header clients
	}

	log.Printf("listening on %s, forwarding to %s (User-Agent: %s)",
		cfg.listen, cfg.upstream, cfg.userAgent)

	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("ua-shim: %v", err)
	}
}

// parseArgs resolves flags first, then falls back to env vars. Flags win so a
// one-off run can override a container's environment.
func parseArgs(args []string, getenv func(string) string) (config, error) {
	fs := flag.NewFlagSet("ua-shim", flag.ContinueOnError)

	var (
		listen   = fs.String("listen", defaultString(getenv("UA_SHIM_LISTEN"), ":8899"), "address to listen on")
		upstream = fs.String("upstream", getenv("UA_SHIM_UPSTREAM"), "upstream base URL, e.g. https://api.example.com/v1")
		ua       = fs.String("user-agent", getenv("UA_SHIM_USER_AGENT"), "User-Agent to send upstream")
		preset   = fs.String("preset", getenv("UA_SHIM_PRESET"), "named User-Agent preset: "+presetNames())
		verbose  = fs.Bool("verbose", getenv("UA_SHIM_VERBOSE") == "1", "log every request")
	)

	if err := fs.Parse(args); err != nil {
		return config{}, err
	}

	// A preset only supplies a value; an explicit -user-agent always wins.
	if *ua == "" && *preset != "" {
		value, ok := presets[strings.ToLower(*preset)]
		if !ok {
			return config{}, fmt.Errorf("unknown preset %q (available: %s)", *preset, presetNames())
		}
		*ua = value
	}
	if *ua == "" {
		return config{}, fmt.Errorf("-user-agent or -preset is required (presets: %s)", presetNames())
	}
	if *upstream == "" {
		return config{}, fmt.Errorf("-upstream is required")
	}

	// The reverse proxy joins request paths onto the upstream URL, so a
	// trailing slash produces "//v1/responses" on some gateways.
	*upstream = strings.TrimRight(*upstream, "/")

	return config{
		listen:    *listen,
		upstream:  *upstream,
		userAgent: *ua,
		verbose:   *verbose,
	}, nil
}

func defaultString(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func presetNames() string {
	names := make([]string, 0, len(presets))
	for _, name := range []string{"codex", "opencode", "hermes", "claude"} {
		names = append(names, name+"="+presets[name])
	}
	return strings.Join(names, ", ")
}

// newProxy builds the reverse proxy. httputil.ReverseProxy already handles the
// parts that are easy to get wrong by hand: hop-by-hop headers, Content-Length,
// chunked bodies, and flushing streamed (SSE) responses.
func newProxy(target *url.URL, userAgent string, verbose bool) (http.Handler, error) {
	proxy := &httputil.ReverseProxy{
		// FlushInterval -1 flushes after every write, which is what streaming
		// model responses need; workers get their bytes as they are produced.
		FlushInterval: -1,
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout:   30 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			// Left unset means Go negotiates h2 for https upstreams, which is
			// what the big gateways expect.
			TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout: 15 * time.Second,
			// Model calls can sit idle for minutes while the model thinks.
			ResponseHeaderTimeout: 0,
			IdleConnTimeout:       90 * time.Second,
			MaxIdleConnsPerHost:   16,
			ForceAttemptHTTP2:     true,
		},
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target) // keeps the incoming path and query
			r.Out.Host = target.Host
			// Replace rather than add: two User-Agent headers make some
			// gateways (nginx in front of them) answer 400.
			r.Out.Header.Set("User-Agent", userAgent)
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("upstream error for %s %s: %v", r.Method, r.URL.Path, err)
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusBadGateway)
			fmt.Fprintf(w, "ua-shim: upstream error: %v\n", err)
		},
	}

	if !verbose {
		return proxy, nil
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("%s %s", r.Method, r.URL.Path)
		proxy.ServeHTTP(w, r)
	}), nil
}
