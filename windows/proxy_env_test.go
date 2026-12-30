package main

import "testing"

func envMap(env []string) map[string]string {
	m := map[string]string{}
	for _, kv := range env {
		for i := 0; i < len(kv); i++ {
			if kv[i] == '=' {
				m[kv[:i]] = kv[i+1:]
				break
			}
		}
	}
	return m
}

func TestBuildProxyEnvInjectsLoopbackSafeSettings(t *testing.T) {
	base := []string{"PATH=C:\\Windows", "USERPROFILE=C:\\Users\\Tong"}
	out := buildProxyEnv(base, proxySettings{enabled: true, server: "127.0.0.1:7890", overrides: "localhost;192.168.*;<local>"})
	m := envMap(out)
	if m["NODE_USE_ENV_PROXY"] != "1" {
		t.Fatalf("NODE_USE_ENV_PROXY not set: %v", m)
	}
	if m["HTTPS_PROXY"] != "http://127.0.0.1:7890" || m["HTTP_PROXY"] != "http://127.0.0.1:7890" {
		t.Fatalf("proxy URL wrong: %v", m)
	}
	np := m["NO_PROXY"]
	for _, want := range []string{"127.0.0.1", "localhost", "::1", "192.168.*"} {
		if !containsEntry(np, want) {
			t.Fatalf("NO_PROXY missing %q: %s", want, np)
		}
	}
	if m["PATH"] != "C:\\Windows" {
		t.Fatalf("base env lost: %v", m)
	}
}

func containsEntry(list, want string) bool {
	for _, item := range splitComma(list) {
		if item == want {
			return true
		}
	}
	return false
}

func splitComma(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == ',' {
			out = append(out, cur)
			cur = ""
		} else {
			cur += string(r)
		}
	}
	return append(out, cur)
}

func TestBuildProxyEnvPerProtocolAndDisabled(t *testing.T) {
	out := buildProxyEnv(nil, proxySettings{enabled: true, server: "http=10.0.0.1:8080;https=10.0.0.2:8443;socks=10.0.0.3:1080"})
	m := envMap(out)
	if m["HTTP_PROXY"] != "http://10.0.0.1:8080" || m["HTTPS_PROXY"] != "http://10.0.0.2:8443" {
		t.Fatalf("per-protocol proxy parse failed: %v", m)
	}
	if got := buildProxyEnv([]string{"PATH=x"}, proxySettings{enabled: false, server: "127.0.0.1:7890"}); len(got) != 1 || got[0] != "PATH=x" {
		t.Fatalf("disabled proxy should leave env untouched: %v", got)
	}
	// User-provided env proxy is respected.
	out2 := buildProxyEnv([]string{"HTTPS_PROXY=http://custom:7890"}, proxySettings{enabled: true, server: "127.0.0.1:1087"})
	m2 := envMap(out2)
	if m2["HTTPS_PROXY"] != "http://custom:7890" || m2["NODE_USE_ENV_PROXY"] != "1" {
		t.Fatalf("user proxy env must win: %v", m2)
	}
}
