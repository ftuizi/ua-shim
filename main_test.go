package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestParseArgsPreset(t *testing.T) {
	cfg, err := parseArgs([]string{
		"-upstream", "https://api.example.com/v1/",
		"-preset", "CODEX",
	}, func(string) string { return "" })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.upstream != "https://api.example.com/v1" {
		t.Errorf("trailing slash not trimmed: %q", cfg.upstream)
	}
	if cfg.userAgent != presets["codex"] {
		t.Errorf("preset not resolved: %q", cfg.userAgent)
	}
	if cfg.listen != ":8899" {
		t.Errorf("default listen: %q", cfg.listen)
	}
}

func TestParseArgsRequiresTarget(t *testing.T) {
	_, err := parseArgs([]string{"-preset", "codex"}, func(string) string { return "" })
	if err == nil || !strings.Contains(err.Error(), "upstream") {
		t.Fatalf("expected missing-upstream error, got %v", err)
	}
	_, err = parseArgs([]string{"-upstream", "https://x/v1"}, func(string) string { return "" })
	if err == nil {
		t.Fatal("expected missing-User-Agent error")
	}
	_, err = parseArgs([]string{"-upstream", "https://x/v1", "-preset", "nope"}, func(string) string { return "" })
	if err == nil {
		t.Fatal("expected unknown-preset error")
	}
}

// The whole point of the tool: one User-Agent upstream, exactly one, and the
// client's own value gone.
func TestProxyRewritesUserAgent(t *testing.T) {
	var gotUA []string
	var gotPath, gotMethod string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Values("User-Agent")
		gotPath = r.URL.Path
		gotMethod = r.Method
		w.Write([]byte("ok"))
	}))
	defer upstream.Close()

	target, _ := url.Parse(upstream.URL + "/v1")
	handler, err := newProxy(target, "codex_cli_rs/0.60.0", false)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httptest.NewServer(handler)
	defer proxy.Close()

	req, _ := http.NewRequest(http.MethodPost, proxy.URL+"/responses", strings.NewReader(`{"input":"hi"}`))
	req.Header.Set("User-Agent", "undici") // what 9router sends
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if len(gotUA) != 1 {
		t.Fatalf("expected exactly one User-Agent, got %v", gotUA)
	}
	if gotUA[0] != "codex_cli_rs/0.60.0" {
		t.Errorf("User-Agent not rewritten: %q", gotUA[0])
	}
	if gotMethod != http.MethodPost {
		t.Errorf("method lost: %s", gotMethod)
	}
	if gotPath != "/v1/responses" {
		t.Errorf("path not joined onto upstream base: %s", gotPath)
	}
}
