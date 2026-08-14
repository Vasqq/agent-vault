package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func writeUseChainFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "config", "proxy"), 0o755); err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile("../../../../scripts/use-chain.sh")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scripts", "use-chain.sh"), script, 0o755); err != nil {
		t.Fatal(err)
	}
	env := []byte("CHAIN=coston2\nCHAIN_URL=https://example.invalid\nEXT_PROXY_URL=\nSIMULATED_TEE=true\nLANGUAGE=go\nDEPLOYMENT_PRIVATE_KEY=\n")
	if err := os.WriteFile(filepath.Join(root, ".env.coston2.example"), env, 0o644); err != nil {
		t.Fatal(err)
	}
	proxy := []byte("# static shared Coston2 testnet configuration\nchain_id = 114\n")
	if err := os.WriteFile(filepath.Join(root, "config", "proxy", "extension_proxy.coston2.docker.toml.example"), proxy, 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func runUseChainFixture(t *testing.T, root string, args ...string) ([]byte, error) {
	t.Helper()
	cmd := exec.Command(filepath.Join(root, "scripts", "use-chain.sh"), args...)
	cmd.Dir = root
	return cmd.CombinedOutput()
}

func TestUseChain_Coston2CreatesOwnerOnlyEnvAndProxyConfig(t *testing.T) {
	root := writeUseChainFixture(t)
	out, err := runUseChainFixture(t, root, "coston2", "go")
	if err != nil {
		t.Fatalf("use-chain coston2: %v\n%s", err, out)
	}
	info, err := os.Stat(filepath.Join(root, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf(".env mode=%#o, want 0600", got)
	}
	proxyTemplate, err := os.ReadFile(filepath.Join(root, "config", "proxy", "extension_proxy.coston2.docker.toml.example"))
	if err != nil {
		t.Fatal(err)
	}
	proxyGot, err := os.ReadFile(filepath.Join(root, "config", "proxy", "extension_proxy.coston2.docker.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(proxyGot, proxyTemplate) {
		t.Fatal("active Coston2 proxy config does not match tracked template")
	}
	if !bytes.Contains(out, []byte("created config/proxy/extension_proxy.coston2.docker.toml")) {
		t.Fatalf("output does not report proxy creation:\n%s", out)
	}
}

func TestUseChain_Coston2PreservesExistingProxyConfig(t *testing.T) {
	root := writeUseChainFixture(t)
	active := filepath.Join(root, "config", "proxy", "extension_proxy.coston2.docker.toml")
	want := []byte("owner-local-marker = true\n")
	if err := os.WriteFile(active, want, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := runUseChainFixture(t, root, "coston2", "go")
	if err != nil {
		t.Fatalf("use-chain coston2: %v\n%s", err, out)
	}
	got, err := os.ReadFile(active)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("existing proxy config changed: got %q want %q", got, want)
	}
	if !bytes.Contains(out, []byte("preserved existing config/proxy/extension_proxy.coston2.docker.toml")) {
		t.Fatalf("output does not report proxy preservation:\n%s", out)
	}
}

func TestUseChain_OtherChainDoesNotInventCoston2ProxyConfig(t *testing.T) {
	root := writeUseChainFixture(t)
	env := []byte("CHAIN=coston\nCHAIN_URL=https://example.invalid\nEXT_PROXY_URL=\nSIMULATED_TEE=true\nLANGUAGE=go\n")
	if err := os.WriteFile(filepath.Join(root, ".env.coston.example"), env, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := runUseChainFixture(t, root, "coston", "go")
	if err != nil {
		t.Fatalf("use-chain coston: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(root, "config", "proxy", "extension_proxy.coston2.docker.toml")); !os.IsNotExist(err) {
		t.Fatalf("non-Coston2 activation created Coston2 proxy config, stat=%v", err)
	}
}
