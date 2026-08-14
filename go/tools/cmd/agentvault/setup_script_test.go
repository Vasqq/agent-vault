package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func setupScriptSourcePath(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs("../../../../scripts/setup.sh")
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func writeSetupFixture(t *testing.T, failingHelper string) (string, string, string) {
	t.Helper()
	root := t.TempDir()
	scripts := filepath.Join(root, "scripts")
	if err := os.MkdirAll(scripts, 0o755); err != nil {
		t.Fatal(err)
	}
	setupData, err := os.ReadFile(setupScriptSourcePath(t))
	if err != nil {
		t.Fatal(err)
	}
	setupPath := filepath.Join(scripts, "setup.sh")
	if err := os.WriteFile(setupPath, setupData, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(root, "helper-order")
	binDir := filepath.Join(root, "bin with spaces")
	for _, helper := range []string{"setup-contract-toolchain.sh", "setup-x402-reference.sh", "install-agentvault.sh"} {
		body := "#!/usr/bin/env bash\nset -eu\nprintf '%s\\n' '" + helper + "' >> \"$AGENTVAULT_SETUP_TEST_MARKER\"\n"
		if helper == "install-agentvault.sh" {
			body += "mkdir -p \"$AGENTVAULT_BIN_DIR\"\n: > \"$AGENTVAULT_BIN_DIR/agentvault\"\n: > \"$AGENTVAULT_BIN_DIR/agentvault-mcp\"\n"
			body += "case \":$PATH:\" in *\":$AGENTVAULT_BIN_DIR:\"*) ;; *) printf 'export PATH=redundant\\n' ;; esac\n"
		}
		if helper == failingHelper {
			body += "exit 37\n"
		}
		if err := os.WriteFile(filepath.Join(scripts, helper), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return setupPath, marker, binDir
}

func runSourcedSetup(t *testing.T, shell, setupPath, marker, binDir string, twice bool) ([]byte, error) {
	t.Helper()
	script := `source "$1" || exit $?`
	if twice {
		script += `; source "$1" || exit $?`
	}
	script += `; printf 'PATH=%s\n' "$PATH"`
	cmd := exec.Command(shell, "-c", script, shell, setupPath)
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(),
		"AGENTVAULT_SETUP_TEST_MARKER="+marker,
		"AGENTVAULT_BIN_DIR="+binDir,
		"PATH=/usr/bin:/bin",
	)
	return cmd.CombinedOutput()
}

func TestSetupScript_SourcedFromBashComposesHelpersAndExportsPath(t *testing.T) {
	setupPath, marker, binDir := writeSetupFixture(t, "")
	out, err := runSourcedSetup(t, "bash", setupPath, marker, binDir, false)
	if err != nil {
		t.Fatalf("source setup.sh: %v\n%s", err, out)
	}
	order, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	wantOrder := "setup-contract-toolchain.sh\nsetup-x402-reference.sh\ninstall-agentvault.sh\n"
	if string(order) != wantOrder {
		t.Fatalf("helper order=%q, want %q", order, wantOrder)
	}
	if !strings.Contains(string(out), "PATH="+binDir+":") {
		t.Fatalf("sourced setup did not prepend bin directory:\n%s", out)
	}
	if strings.Contains(string(out), "export PATH=") {
		t.Fatalf("composed setup printed a redundant PATH command:\n%s", out)
	}
}

func TestSetupScript_SourcedFromZshComposesHelpersAndExportsPath(t *testing.T) {
	if _, err := exec.LookPath("zsh"); err != nil {
		t.Skip("zsh not installed")
	}
	setupPath, marker, binDir := writeSetupFixture(t, "")
	out, err := runSourcedSetup(t, "zsh", setupPath, marker, binDir, false)
	if err != nil {
		t.Fatalf("source setup.sh from zsh: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "PATH="+binDir+":") {
		t.Fatalf("zsh setup did not prepend bin directory:\n%s", out)
	}
}

func TestSetupScript_StopsAtFailingHelper(t *testing.T) {
	setupPath, marker, binDir := writeSetupFixture(t, "setup-x402-reference.sh")
	out, err := runSourcedSetup(t, "bash", setupPath, marker, binDir, false)
	if err == nil {
		t.Fatalf("setup succeeded despite helper failure:\n%s", out)
	}
	order, readErr := os.ReadFile(marker)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if got, want := string(order), "setup-contract-toolchain.sh\nsetup-x402-reference.sh\n"; got != want {
		t.Fatalf("helper order=%q, want %q", got, want)
	}
	if !strings.Contains(string(out), "setup-x402-reference.sh failed") {
		t.Fatalf("failure does not name helper:\n%s", out)
	}
}

func TestSetupScript_ExecutedDirectlyNamesSourceFixBeforeRunningHelpers(t *testing.T) {
	setupPath, marker, binDir := writeSetupFixture(t, "")
	cmd := exec.Command("bash", setupPath)
	cmd.Env = append(os.Environ(),
		"AGENTVAULT_SETUP_TEST_MARKER="+marker,
		"AGENTVAULT_BIN_DIR="+binDir,
	)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("direct execution succeeded:\n%s", out)
	}
	if !strings.Contains(string(out), "source ./scripts/setup.sh") {
		t.Fatalf("direct execution lacks source fix:\n%s", out)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("direct execution ran helpers, marker stat=%v", err)
	}
}

func TestSetupScript_RerunDoesNotDuplicatePathEntry(t *testing.T) {
	setupPath, marker, binDir := writeSetupFixture(t, "")
	out, err := runSourcedSetup(t, "bash", setupPath, marker, binDir, true)
	if err != nil {
		t.Fatalf("source setup twice: %v\n%s", err, out)
	}
	pathLine := ""
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "PATH=") {
			pathLine = line
		}
	}
	if got := strings.Count(pathLine, binDir); got != 1 {
		t.Fatalf("bin directory appears %d times in %q, want once", got, pathLine)
	}
}
