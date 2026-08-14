package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateDemo_ProtectedTreeChecksumUsesPortableCLocale(t *testing.T) {
	projectDir := t.TempDir()
	validatePath := filepath.Join(projectDir, "scripts", "validate-demo.sh")
	copyVendorScript(t, filepath.Join(vendorScriptSourceDir(t), "validate-demo.sh"), validatePath)

	const protectedHash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	const protectedPath = "go/pkg/x402/protected.go"
	writeVendorFixture(t, filepath.Join(projectDir, protectedPath), "package x402\n", 0o600)
	for _, dir := range []string{"go/tools", "contracts", "go/internal/extension"} {
		if err := os.MkdirAll(filepath.Join(projectDir, dir), 0o700); err != nil {
			t.Fatalf("create inert project directory %s: %v", dir, err)
		}
	}
	writeVendorFixture(t, filepath.Join(projectDir, "scripts", "demo-baseline.sha256"), protectedHash+"  "+protectedPath+"\n", 0o600)

	fakeBin := filepath.Join(projectDir, "fake-bin")
	writeVendorFixture(t, filepath.Join(fakeBin, "forge"), "#!/bin/sh\nprintf '%s\\n' '1 tests passed, 0 failed'\n", 0o700)
	writeVendorFixture(t, filepath.Join(fakeBin, "go"), "#!/bin/sh\nexit 0\n", 0o700)
	writeVendorFixture(t, filepath.Join(fakeBin, "git"), "#!/bin/sh\nexit 0\n", 0o700)
	localeMarker := filepath.Join(projectDir, "shasum-locale.txt")
	writeVendorFixture(t, filepath.Join(fakeBin, "shasum"), `#!/usr/bin/env bash
set -euo pipefail
printf 'LC_ALL=%s LANG=%s LC_CTYPE=%s\n' "${LC_ALL-}" "${LANG-}" "${LC_CTYPE-}" >"$AGENTVAULT_TEST_LOCALE_MARKER"
if [[ "${LC_ALL-}" != "C" || "${LANG-}" != "C" ]]; then
  printf '%s\n' 'panic: locale.c: Could not change LC_CTYPE' >&2
  exit 70
fi
for path in "$@"; do
  [[ "$path" == "-a" || "$path" == "256" ]] && continue
  printf '%s  %s\n' '`+protectedHash+`' "$path"
done
`, 0o700)

	cmd := exec.Command("bash", validatePath)
	cmd.Dir = projectDir
	cmd.Env = vendorFixtureEnv(map[string]string{
		"PATH":                          fakeBin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"OUT_DIR":                       filepath.Join(projectDir, "missing-demo-out"),
		"LC_ALL":                        "C.UTF-8",
		"LC_CTYPE":                      "C.UTF-8",
		"LANG":                          "en_US.UTF-8",
		"AGENTVAULT_TEST_LOCALE_MARKER": localeMarker,
	})
	output, _ := cmd.CombinedOutput() // later missing-receipt checks intentionally fail
	if !strings.Contains(string(output), "PASS  protected trees byte-unchanged") {
		t.Fatalf("validate-demo checksum path failed under the poisoned locale:\n%s", output)
	}
	marker, err := os.ReadFile(localeMarker)
	if err != nil {
		t.Fatalf("checksum path did not invoke shasum: %v", err)
	}
	if !strings.Contains(string(marker), "LC_ALL=C LANG=C") {
		t.Fatalf("shasum did not receive the portable C locale: %s", marker)
	}
}
