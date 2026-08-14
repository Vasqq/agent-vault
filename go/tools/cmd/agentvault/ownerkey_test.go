package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/crypto"
)

const inertOwnerKey = "4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7"

func writeOwnerEnv(t *testing.T, root, value string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(root, ".env")
	if err := os.WriteFile(path, []byte("CHAIN=coston2\nDEPLOYMENT_PRIVATE_KEY="+value+"\n"), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadOwnerPrivateKey_LoadsMode0600Env(t *testing.T) {
	root := t.TempDir()
	writeOwnerEnv(t, root, inertOwnerKey, 0o600)
	key, err := loadOwnerPrivateKey(root)
	if err != nil {
		t.Fatal(err)
	}
	wantKey, err := crypto.HexToECDSA(inertOwnerKey)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := crypto.PubkeyToAddress(key.PublicKey).Hex(), crypto.PubkeyToAddress(wantKey.PublicKey).Hex(); got != want {
		t.Fatalf("Owner address=%s, want %s", got, want)
	}
}

func TestLoadOwnerPrivateKey_AcceptsOptional0xPrefix(t *testing.T) {
	root := t.TempDir()
	writeOwnerEnv(t, root, "0x"+inertOwnerKey, 0o600)
	if _, err := loadOwnerPrivateKey(root); err != nil {
		t.Fatalf("optional 0x prefix rejected: %v", err)
	}
}

func TestLoadOwnerPrivateKey_RejectsUnsafeFiles(t *testing.T) {
	tests := []struct {
		name string
		make func(*testing.T, string)
		want string
	}{
		{name: "missing", make: func(*testing.T, string) {}, want: ".env is missing"},
		{name: "empty", make: func(t *testing.T, root string) { writeOwnerEnv(t, root, "", 0o600) }, want: "DEPLOYMENT_PRIVATE_KEY is empty"},
		{name: "malformed", make: func(t *testing.T, root string) { writeOwnerEnv(t, root, "not-a-key", 0o600) }, want: "DEPLOYMENT_PRIVATE_KEY must be"},
		{name: "world-readable", make: func(t *testing.T, root string) { writeOwnerEnv(t, root, inertOwnerKey, 0o644) }, want: "chmod 600 .env"},
		{name: "symlink", make: func(t *testing.T, root string) {
			target := filepath.Join(root, "owner-secret")
			if err := os.WriteFile(target, []byte("DEPLOYMENT_PRIVATE_KEY="+inertOwnerKey+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, filepath.Join(root, ".env")); err != nil {
				t.Fatal(err)
			}
		}, want: "regular non-symlink"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			tc.make(t, root)
			_, err := loadOwnerPrivateKey(root)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error=%v, want text %q", err, tc.want)
			}
			if strings.Contains(err.Error(), inertOwnerKey) {
				t.Fatal("error leaked key value")
			}
		})
	}
}

func TestLoadOwnerPrivateKey_IgnoresAmbientDeploymentKey(t *testing.T) {
	root := t.TempDir()
	writeOwnerEnv(t, root, "", 0o600)
	t.Setenv("DEPLOYMENT_PRIVATE_KEY", inertOwnerKey)
	_, err := loadOwnerPrivateKey(root)
	if err == nil || !strings.Contains(err.Error(), "DEPLOYMENT_PRIVATE_KEY is empty") {
		t.Fatalf("ambient key affected loader: %v", err)
	}
}
