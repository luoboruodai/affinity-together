package main

import "strings"

// Pure proxy settings model for Windows Internet Settings.
// Kept free of build tags so it can be unit-tested on any host OS.
type proxySettings struct {
	enabled   bool
	server    string
	overrides string
}

func isLoopbackNoProxyEntry(entry string) bool {
	e := strings.ToLower(strings.TrimSpace(entry))
	return e == "localhost" || e == "127.0.0.1" || e == "::1" || e == "[::1]"
}

func proxyURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// Only http:// or https:// proxies are supported by undici EnvHttpProxyAgent.
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "socks=") || strings.HasPrefix(lower, "socks5://") || strings.HasPrefix(lower, "socks://") {
		return ""
	}
	if strings.Contains(s, "://") {
		return s
	}
	return "http://" + s
}

func normalizeProxyServer(server string) (httpProxy, httpsProxy string) {
	s := strings.TrimSpace(server)
	if s == "" {
		return "", ""
	}
	if strings.Contains(s, "=") {
		for _, part := range strings.Split(s, ";") {
			pair := strings.SplitN(strings.TrimSpace(part), "=", 2)
			if len(pair) != 2 {
				continue
			}
			key := strings.ToLower(strings.TrimSpace(pair[0]))
			switch key {
			case "http":
				httpProxy = proxyURL(pair[1])
			case "https":
				httpsProxy = proxyURL(pair[1])
			}
		}
		if httpsProxy == "" {
			httpsProxy = httpProxy
		}
		return httpProxy, httpsProxy
	}
	u := proxyURL(s)
	return u, u
}

func normalizeNoProxy(overrides string) string {
	parts := make([]string, 0, 8)
	seen := map[string]bool{}
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || strings.EqualFold(p, "<local>") {
			return
		}
		key := strings.ToLower(p)
		if !seen[key] {
			seen[key] = true
			parts = append(parts, p)
		}
	}
	// Always bypass loopback so Affinity MCP (127.0.0.1:6767) never goes through a proxy.
	add("127.0.0.1")
	add("localhost")
	add("::1")
	for _, p := range strings.FieldsFunc(overrides, func(r rune) bool { return r == ';' || r == ',' }) {
		add(p)
	}
	return strings.Join(parts, ",")
}

func hasEnvKey(env []string, key string) bool {
	prefix := strings.ToLower(key) + "="
	for _, kv := range env {
		if strings.HasPrefix(strings.ToLower(kv), prefix) {
			return true
		}
	}
	return false
}

func setEnv(env []string, key, value string) []string {
	prefix := strings.ToLower(key) + "="
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(strings.ToLower(kv), prefix) {
			out = append(out, kv)
		}
	}
	return append(out, key+"="+value)
}

// buildProxyEnv injects Node's built-in env proxy flag (NODE_USE_ENV_PROXY=1 on Node 24)
// from Windows system proxy settings without touching any system network configuration.
// Loopback is always excluded via NO_PROXY; existing user proxy env vars are respected.
func buildProxyEnv(baseEnv []string, s proxySettings) []string {
	env := append([]string(nil), baseEnv...)
	if hasEnvKey(env, "HTTPS_PROXY") || hasEnvKey(env, "HTTP_PROXY") {
		env = setEnv(env, "NODE_USE_ENV_PROXY", "1")
		return env
	}
	if !s.enabled {
		return env
	}
	httpProxy, httpsProxy := normalizeProxyServer(s.server)
	if httpProxy == "" && httpsProxy == "" {
		return env
	}
	if httpProxy == "" {
		httpProxy = httpsProxy
	}
	if httpsProxy == "" {
		httpsProxy = httpProxy
	}
	env = setEnv(env, "NODE_USE_ENV_PROXY", "1")
	env = setEnv(env, "HTTP_PROXY", httpProxy)
	env = setEnv(env, "HTTPS_PROXY", httpsProxy)
	env = setEnv(env, "NO_PROXY", normalizeNoProxy(s.overrides))
	return env
}
