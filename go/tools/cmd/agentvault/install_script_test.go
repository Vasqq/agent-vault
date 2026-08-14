package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func installScriptPath(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs("../../../../scripts/install-agentvault.sh")
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func writeFakeInstallGo(t *testing.T, dir, marker string, failMCP bool) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	fail := ""
	if failMCP {
		fail = `
case "$*" in
  *agentvault-mcp*) exit 42 ;;
esac`
	}
	script := `#!/usr/bin/env bash
set -eu
printf '%s|%s\n' "$PWD" "$*" >> "$AGENTVAULT_INSTALL_TEST_MARKER"
out=''
while [ "$#" -gt 0 ]; do
  if [ "$1" = '-o' ]; then out="$2"; break; fi
  shift
done
` + fail + `
mkdir -p "$(dirname "$out")"
: > "$out"
`
	path := filepath.Join(dir, "go")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGENTVAULT_INSTALL_TEST_MARKER", marker)
}

func installCommand(t *testing.T, script, binDir, fakeBin string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("bash", script)
	cmd.Env = append(os.Environ(),
		"AGENTVAULT_BIN_DIR="+binDir,
		"PATH="+fakeBin+":/usr/bin:/bin",
	)
	return cmd
}

func TestInstallAgentVault_BuildsBothBinariesFromAnyDirectory(t *testing.T) {
	root := t.TempDir()
	binDir := filepath.Join(root, "bin with spaces")
	fakeBin := filepath.Join(root, "fake tools")
	marker := filepath.Join(root, "go calls")
	writeFakeInstallGo(t, fakeBin, marker, false)

	cmd := installCommand(t, installScriptPath(t), binDir, fakeBin)
	cmd.Dir = filepath.Join(root, "working directory with spaces")
	if err := os.MkdirAll(cmd.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("installer failed: %v\n%s", err, out)
	}

	for _, name := range []string{"agentvault", "agentvault-mcp"} {
		if _, err := os.Stat(filepath.Join(binDir, name)); err != nil {
			t.Errorf("installed %s: %v", name, err)
		}
	}
	calls, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(calls)), "\n")
	if len(lines) != 2 {
		t.Fatalf("go calls=%q, want exactly two", lines)
	}
	wantToolsDir, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{
		"build -o " + filepath.Join(binDir, "agentvault") + " ./cmd/agentvault",
		"build -o " + filepath.Join(binDir, "agentvault-mcp") + " ./cmd/agentvault-mcp",
	} {
		if lines[i] != wantToolsDir+"|"+want {
			t.Errorf("go call %d=%q, want %q", i, lines[i], wantToolsDir+"|"+want)
		}
	}
	wantExport := `export PATH="` + binDir + `:$PATH"`
	if !strings.Contains(string(out), wantExport) {
		t.Errorf("installer output missing exact PATH guidance %q:\n%s", wantExport, out)
	}
}

func TestInstallAgentVault_FailurePropagates(t *testing.T) {
	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	fakeBin := filepath.Join(root, "fake-bin")
	marker := filepath.Join(root, "go-calls")
	writeFakeInstallGo(t, fakeBin, marker, true)

	cmd := installCommand(t, installScriptPath(t), binDir, fakeBin)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("installer succeeded despite second go build failure:\n%s", out)
	}
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 42 {
		t.Fatalf("installer error=%v, want propagated exit 42", err)
	}
}

func TestInstallAgentVault_SourcingDoesNotChangeWorkingDirectory(t *testing.T) {
	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	fakeBin := filepath.Join(root, "fake-bin")
	marker := filepath.Join(root, "go-calls")
	writeFakeInstallGo(t, fakeBin, marker, false)

	cmd := exec.Command("bash", "-c", `before=$PWD; . "$1" >/dev/null; test "$PWD" = "$before"`, "bash", installScriptPath(t))
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"AGENTVAULT_BIN_DIR="+binDir,
		"PATH="+fakeBin+":/usr/bin:/bin",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sourcing installer changed cwd or failed: %v\n%s", err, out)
	}
}

func TestInstallAgentVault_RejectsSourceTreeDestinationBeforeBuild(t *testing.T) {
	root := t.TempDir()
	projectDir := filepath.Dir(filepath.Dir(installScriptPath(t)))
	projectLink := filepath.Join(root, "AgentVault source link with spaces")
	if err := os.Symlink(projectDir, projectLink); err != nil {
		t.Fatal(err)
	}
	fakeBin := filepath.Join(root, "fake tools")
	if err := os.MkdirAll(fakeBin, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeGo := `#!/usr/bin/env bash
printf '%s\n' "$*" >> "$AGENTVAULT_INSTALL_TEST_MARKER"
`
	if err := os.WriteFile(filepath.Join(fakeBin, "go"), []byte(fakeGo), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name   string
		binDir string
		real   string
	}{
		{name: "source root through symlink", binDir: projectLink, real: projectDir},
		{name: "source descendant through symlink", binDir: filepath.Join(projectLink, "go"), real: filepath.Join(projectDir, "go")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			marker := filepath.Join(root, strings.ReplaceAll(tc.name, " ", "-")+"-calls")
			t.Setenv("AGENTVAULT_INSTALL_TEST_MARKER", marker)
			for _, name := range []string{"agentvault", "agentvault-mcp"} {
				if _, err := os.Stat(filepath.Join(tc.real, name)); !os.IsNotExist(err) {
					t.Fatalf("test requires absent pre-existing %s binary, stat err=%v", name, err)
				}
			}

			cmd := installCommand(t, installScriptPath(t), tc.binDir, fakeBin)
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("installer accepted source-tree destination %q:\n%s", tc.binDir, out)
			}
			if !strings.Contains(string(out), "outside the AgentVault source tree") {
				t.Errorf("installer error is not actionable:\n%s", out)
			}
			if calls, err := os.ReadFile(marker); err == nil {
				t.Errorf("installer invoked go before rejecting destination: %q", calls)
			} else if !os.IsNotExist(err) {
				t.Fatal(err)
			}
			for _, name := range []string{"agentvault", "agentvault-mcp"} {
				if _, err := os.Stat(filepath.Join(tc.real, name)); !os.IsNotExist(err) {
					t.Errorf("installer created forbidden source-tree binary %s, stat err=%v", name, err)
				}
			}
		})
	}
}
