// up.go is Task 5 of the onboarding CLI (see
// docs/superpowers/plans/2026-08-07-onboarding-packaging-runyourown.md):
// 'agentvault up' (ONB-01), the one-command bring-up of a developer's OWN
// AgentVault instance — enclave (Docker + tunnel) + gateway + reference
// x402 server, their OWN deployed+initialized Vault, their OWN machine
// pinned as activeMachine — plus ONB-02's preflight ('up --check').
//
// SCOPE (binding — see the plan's Task 5 and this task's brief): this file
// is the Go SHELL around the bring-up, unit-tested WITHOUT ever touching
// Docker, a live chain, or a real subprocess. It owns exactly three things:
//  1. Preflight — local-machine checks (Docker/key/tunnel/indexer-creds)
//     that run before anything starts, via the prereqChecker seam.
//  2. Invoking scripts/agentvault-up.sh (the actual orchestration — Docker,
//     forge/cast, register-*, the enclave) via the upRunner seam and
//     parsing its result.
//  3. Writing the Instance config (config.go's Instance/Save, reused
//     unchanged) and printing a health summary from what the script itself
//     already established (its own health-wait loops — see
//     scripts/agentvault-up.sh's header comment).
//
// The FULL LIVE bring-up — Docker actually building, forge actually
// deploying, the FTDC attestation flow actually reaching PRODUCTION — is
// explicitly NOT unit-tested here (the brief: "the live Docker/tunnel/
// deploy/register is exercised at Task 8"). Every test in up_test.go
// injects a fake prereqChecker and a fake upRunner; neither ever shells out.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	_ "github.com/go-sql-driver/mysql"

	"github.com/spf13/cobra"
)

// defaultCoston2RPCURL mirrors every other script/command's own Coston2
// default (scripts/x402-server.sh, scripts/x402-policy-setup.sh, health.go
// has no such default because it always has an Instance already — 'up' is
// the one command that runs BEFORE an Instance exists, so it needs its own).
const defaultCoston2RPCURL = "https://coston2-api.flare.network/ext/C/rpc"

// upScriptRelPath is where the orchestration script this task also adds
// lives, relative to the repo root.
const upScriptRelPath = "scripts/agentvault-up.sh"

// indexerTomlRelPath is the Coston2 indexer-DB credentials file a developer
// must fill in from its .example template (DEPLOYMENT_STEPS.md's "Indexer
// DB credentials" section) before the enclave's ext-proxy can start.
const indexerTomlRelPath = "config/proxy/extension_proxy.coston2.docker.toml"

const indexerTomlTemplateRelPath = indexerTomlRelPath + ".example"

const x402SetupRelPath = "scripts/setup-x402-reference.sh"
const contractSetupRelPath = "scripts/setup-contract-toolchain.sh"

var requiredUpLayout = []string{
	".gitmodules",
	".env.coston2.example",
	"README.md",
	"foundry.toml",
	"foundry.lock",
	"soldeer.lock",
	"remappings.txt",
	"lib/forge-std",
	upScriptRelPath,
	"scripts/use-chain.sh",
	"scripts/x402-server.sh",
	"scripts/agentvault-vendors.sh",
	x402SetupRelPath,
	contractSetupRelPath,
	"scripts/generate-bindings.sh",
	"scripts/start-services.sh",
	"scripts/stop-services.sh",
	"scripts/post-build.sh",
	"docker-compose.yaml",
	"docker-compose.coston2.yaml",
	"proxy/Dockerfile",
	"contracts/AgentVault.sol",
	"test/mocks/SettlementUSDT0.sol",
	"test/mocks/X402Facilitator.sol",
	"config/coston2/deployed-addresses.json",
	indexerTomlTemplateRelPath,
	"go/tools/cmd/register-extension",
	"go/tools/cmd/allow-tee-version",
	"go/tools/cmd/set-governance",
	"go/tools/cmd/register-tee",
	"go/tools/cmd/check-tee-state",
	"go/tools/cmd/agentvault-gateway",
	"go/tools/cmd/agentvault-mcp",
	"go/tools/cmd/x402-demo",
	"go/tools/cmd/mint-credential",
	"go/tools/pkg/agentpay",
	"go/tools/pkg/configs",
	"go/tools/pkg/fccutils",
	"go/tools/pkg/support",
	"go/tools/pkg/contracts",
	"go/tools/pkg/utils",
	"go/tools/pkg/validate",
}

// ---- Preflight (ONB-02) -----------------------------------------------

// prereqChecker is the local-machine capability 'up' preflight needs —
// nothing here touches the orchestration script or writes any file.
// Production (systemPrereqChecker) really runs `docker info`, really dials
// the chain to check a balance, really calls exec.LookPath, and really
// stats a file; tests inject a fake — mirrors every other seam in this
// package (funder, policySetter, vaultController, healthReader).
type prereqChecker interface {
	// DockerRunning reports whether a Docker daemon is reachable.
	DockerRunning(ctx context.Context) bool
	// KeyFunded reports whether the Owner key loaded from the private root .env
	// has an address with a positive C2FLR balance. address is returned even
	// on funded=false when it could be derived.
	KeyFunded(ctx context.Context) (funded bool, address string, err error)
	// ExecutableAvailable reports whether a required executable is on
	// $PATH. Production uses exec.LookPath for go, forge, cast, and the
	// selected tunnel tools; tests inject exact availability.
	ExecutableAvailable(tool string) bool
	// IndexerCredsConfigured reports whether the Coston2 indexer-DB TOML
	// exists and matches the committed canonical shared Coston2 values.
	IndexerCredsConfigured() bool
	// ToolVersion runs the tool's inert version command.
	ToolVersion(ctx context.Context, tool string) (string, error)
	// NgrokTunnelProbe performs a bounded real tunnel handshake before the
	// gas-spending orchestration runner starts, then stops and reaps it.
	NgrokTunnelProbe(ctx context.Context) error
	// DockerComposeVersion verifies the v2 `docker compose` plugin.
	DockerComposeVersion(ctx context.Context) (string, error)
	// IndexerDBUsable verifies the canonical DB can actually be reached and
	// authenticated before Docker or gas-spending orchestration starts.
	IndexerDBUsable(ctx context.Context) error
	// ReferenceServerReady verifies the external official checkout, exact
	// commit/source, and frozen-lockfile dependencies without installing.
	ReferenceServerReady(ctx context.Context) error
	// FoundryProjectReady verifies the pinned Solidity dependency and the
	// ignored generated binding required by clean-clone Go builds.
	FoundryProjectReady(ctx context.Context) error
	// RequiredLayoutMissing returns source/config paths needed later by up.
	RequiredLayoutMissing() []string
	// ExternalBinariesMissing returns CLI/MCP binaries absent from PATH or
	// incorrectly built inside the repository.
	ExternalBinariesMissing() []string
	// OccupiedPorts returns required local ports already in use.
	OccupiedPorts(tunnelMode string) []int
}

// preflightCheck / preflightReport mirror health.go's doctorCheck/
// doctorReport shape exactly (Name/OK/Problem/Fix, omitempty on the
// unwanted-when-OK fields) — this package's one established convention for
// "a list of named pass/fail checks, each stating its own fix" (ONB-02).
type preflightCheck struct {
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Problem string `json:"problem,omitempty"`
	Fix     string `json:"fix,omitempty"`
}

type preflightReport struct {
	OK     bool             `json:"ok"`
	Checks []preflightCheck `json:"checks"`
}

func (r preflightReport) String() string {
	var b strings.Builder
	if r.OK {
		b.WriteString("agentvault up: prerequisites OK\n")
	} else {
		b.WriteString("agentvault up: prerequisites NOT met\n")
	}
	for _, c := range r.Checks {
		mark := "OK  "
		if !c.OK {
			mark = "FAIL"
		}
		fmt.Fprintf(&b, "[%s] %s\n", mark, c.Name)
		if !c.OK {
			fmt.Fprintf(&b, "     problem: %s\n", c.Problem)
			fmt.Fprintf(&b, "     fix:     %s\n", c.Fix)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// checkDockerRunning is one of the brief's four named prerequisites.
func checkDockerRunning(running bool) preflightCheck {
	const name = "Docker"
	if !running {
		return preflightCheck{
			Name: name, OK: false,
			Problem: "Docker is not running (or not reachable)",
			Fix:     "start Docker Desktop (or your Docker daemon), then re-run 'agentvault up'",
		}
	}
	return preflightCheck{Name: name, OK: true}
}

func checkExecutableAvailable(tool string, available bool) preflightCheck {
	name := fmt.Sprintf("%s executable", tool)
	if available {
		return preflightCheck{Name: name, OK: true}
	}

	var fix string
	switch tool {
	case "go":
		fix = "install Go 1.25.1+ from https://go.dev/dl/, ensure 'go' is on PATH, then re-run 'agentvault up --check'"
	case "forge", "cast":
		fix = fmt.Sprintf("install Foundry from https://getfoundry.sh/, run 'foundryup', ensure '%s' is on PATH, then re-run 'agentvault up --check'", tool)
	default:
		fix = fmt.Sprintf("install %s, ensure it is on PATH, then re-run 'agentvault up --check'", tool)
	}
	return preflightCheck{
		Name:    name,
		OK:      false,
		Problem: fmt.Sprintf("required executable '%s' was not found on PATH", tool),
		Fix:     fix,
	}
}

var semanticVersionPattern = regexp.MustCompile(`(?i)(?:^|[^0-9])v?([0-9]+)\.([0-9]+)(?:\.([0-9]+))?`)

func versionAtLeast(output, minimum string) bool {
	parse := func(value string) ([3]int, bool) {
		match := semanticVersionPattern.FindStringSubmatch(value)
		if match == nil {
			return [3]int{}, false
		}
		var result [3]int
		for i := 0; i < 3; i++ {
			if i+1 < len(match) && match[i+1] != "" {
				result[i], _ = strconv.Atoi(match[i+1])
			}
		}
		return result, true
	}
	got, ok := parse(output)
	if !ok {
		return false
	}
	want, ok := parse(minimum)
	if !ok {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return got[i] > want[i]
		}
	}
	return true
}

func checkToolVersion(name, tool, output, minimum, fix string, err error) preflightCheck {
	if err != nil {
		return preflightCheck{Name: name, OK: false,
			Problem: fmt.Sprintf("could not run '%s --version': %v", tool, err), Fix: fix}
	}
	if !versionAtLeast(output, minimum) {
		return preflightCheck{Name: name, OK: false,
			Problem: fmt.Sprintf("%s version is unsupported or unreadable: %q (need %s+)", tool, strings.TrimSpace(output), minimum), Fix: fix}
	}
	return preflightCheck{Name: name, OK: true}
}

// checkUsableTool deliberately requires only an executable with a readable
// version. The repository's curl usage (-s/-f/-o/-X) does not justify an
// invented minimum version; the check proves availability and basic usability.
func checkUsableTool(name, tool, output, fix string, err error) preflightCheck {
	if err != nil {
		return preflightCheck{Name: name, OK: false,
			Problem: fmt.Sprintf("could not run '%s --version': %v", tool, err), Fix: fix}
	}
	if strings.TrimSpace(output) == "" {
		return preflightCheck{Name: name, OK: false,
			Problem: fmt.Sprintf("'%s --version' returned no version output", tool), Fix: fix}
	}
	return preflightCheck{Name: name, OK: true}
}

func checkDockerComposeVersion(output string, err error) preflightCheck {
	const fix = "install/update Docker Desktop with Docker Compose v2.20+, then re-run 'agentvault up --check'"
	if err != nil {
		return preflightCheck{Name: "Docker Compose version", OK: false,
			Problem: fmt.Sprintf("'docker compose version' failed: %v", err), Fix: fix}
	}
	if !versionAtLeast(output, "2.20.0") {
		return preflightCheck{Name: "Docker Compose version", OK: false,
			Problem: fmt.Sprintf("Docker Compose version is unsupported or unreadable: %q (need 2.20+)", strings.TrimSpace(output)), Fix: fix}
	}
	return preflightCheck{Name: "Docker Compose version", OK: true}
}

// checkKeyFunded is one of the brief's four named prerequisites. err
// (a chain-dial/read failure) is reported distinctly from "not funded" —
// both are ONB-02 problems, but they have different fixes.
func checkKeyFunded(funded bool, address string, err error) preflightCheck {
	const name = "Coston2 key funded"
	if err != nil {
		if errors.Is(err, errMalformedDeploymentKey) || strings.Contains(err.Error(), "parse DEPLOYMENT_PRIVATE_KEY") {
			return preflightCheck{
				Name: name, OK: false,
				Problem: "Owner private key in the private root .env is malformed",
				Fix:     "put a valid 64-hex-character DEPLOYMENT_PRIVATE_KEY in .env, run 'chmod 600 .env', then re-run 'agentvault up --check'",
			}
		}
		return preflightCheck{
			Name: name, OK: false,
			Problem: fmt.Sprintf("could not check the Owner address balance: %v", err),
			Fix:     "check CHAIN_URL is reachable, then re-run 'agentvault up --check'",
		}
	}
	if !funded {
		if address == "" {
			return preflightCheck{
				Name: name, OK: false,
				Problem: "Owner private key is missing from the private root .env",
				Fix:     "set DEPLOYMENT_PRIVATE_KEY in .env, run 'chmod 600 .env', fund its address at https://faucet.flare.network/coston2, then re-run 'agentvault up --check'",
			}
		}
		return preflightCheck{
			Name: name, OK: false,
			Problem: fmt.Sprintf("%s has no C2FLR balance", address),
			Fix:     fmt.Sprintf("fund %s at https://faucet.flare.network/coston2 (generously — a fresh run deploys three contracts and registers a TEE machine), then re-run 'agentvault up --check'", address),
		}
	}
	return preflightCheck{Name: name, OK: true}
}

func checkTunnelMode(mode string, cloudflaredAvailable, ngrokAvailable bool) (string, preflightCheck) {
	if mode == "" {
		mode = "auto"
	}
	const name = "tunnel mode"
	fail := func(problem, fix string) (string, preflightCheck) {
		return "", preflightCheck{Name: name, OK: false, Problem: problem, Fix: fix}
	}
	switch mode {
	case "auto":
		if cloudflaredAvailable {
			return "cloudflared", preflightCheck{Name: name, OK: true}
		}
		if ngrokAvailable {
			return "ngrok", preflightCheck{Name: name, OK: true}
		}
		return fail("AGENTVAULT_TUNNEL=auto found neither cloudflared nor ngrok", "install cloudflared or ngrok, or explicitly set advanced escape hatch AGENTVAULT_TUNNEL=none")
	case "cloudflared":
		if cloudflaredAvailable {
			return mode, preflightCheck{Name: name, OK: true}
		}
		return fail("AGENTVAULT_TUNNEL=cloudflared but cloudflared is not installed", "install cloudflared, or choose AGENTVAULT_TUNNEL=ngrok or none")
	case "ngrok":
		if ngrokAvailable {
			return mode, preflightCheck{Name: name, OK: true}
		}
		return fail("AGENTVAULT_TUNNEL=ngrok but ngrok is not installed", "install ngrok, or choose AGENTVAULT_TUNNEL=cloudflared or none")
	case "none":
		return "none", preflightCheck{Name: name, OK: true}
	default:
		return fail(fmt.Sprintf("unknown AGENTVAULT_TUNNEL=%s", mode), "set AGENTVAULT_TUNNEL to one of: auto, cloudflared, ngrok, none")
	}
}

func checkNgrokTunnelProbe(err error) preflightCheck {
	const name = "ngrok tunnel authentication/readiness"
	if err != nil {
		return preflightCheck{
			Name:    name,
			OK:      false,
			Problem: fmt.Sprintf("short-lived ngrok tunnel handshake failed: %v", err),
			Fix:     "configure/authenticate ngrok with 'ngrok config add-authtoken <your-token>', then re-run 'agentvault up --check'",
		}
	}
	return preflightCheck{Name: name, OK: true}
}

// checkIndexerCreds is one of the brief's four named prerequisites.
func checkIndexerCreds(configured bool) preflightCheck {
	const name = "canonical indexer config"
	if !configured {
		return preflightCheck{
			Name: name, OK: false,
			Problem: fmt.Sprintf("%s is missing, malformed, or does not match the canonical shared Coston2 template", indexerTomlRelPath),
			Fix:     fmt.Sprintf("cp %s %s && agentvault up --check", indexerTomlTemplateRelPath, indexerTomlRelPath),
		}
	}
	return preflightCheck{Name: name, OK: true}
}

func checkIndexerDBUsable(err error) preflightCheck {
	if err != nil {
		return preflightCheck{Name: "indexer database usability", OK: false,
			Problem: fmt.Sprintf("canonical shared Coston2 indexer database is not usable: %v", err),
			Fix:     fmt.Sprintf("cp %s %s, verify network access to the configured DB, then re-run 'agentvault up --check'", indexerTomlTemplateRelPath, indexerTomlRelPath)}
	}
	return preflightCheck{Name: "indexer database usability", OK: true}
}

func checkReferenceServer(err error) preflightCheck {
	if err != nil {
		return preflightCheck{Name: "reference server checkout/source/dependencies", OK: false,
			Problem: fmt.Sprintf("pinned Flare reference server is not ready: %v", err),
			Fix:     "run './scripts/setup-x402-reference.sh', then re-run 'agentvault up --check'"}
	}
	return preflightCheck{Name: "reference server checkout/source/dependencies", OK: true}
}

func checkFoundryProject(err error) preflightCheck {
	if err != nil {
		return preflightCheck{Name: "Foundry dependency/generated bindings", OK: false,
			Problem: fmt.Sprintf("pinned Solidity dependency or generated Go binding is not ready: %v", err),
			Fix:     "run './scripts/setup-contract-toolchain.sh', then re-run 'agentvault up --check'"}
	}
	return preflightCheck{Name: "Foundry dependency/generated bindings", OK: true}
}

func checkRequiredLayout(missing []string) preflightCheck {
	if len(missing) > 0 {
		return preflightCheck{Name: "required source layout", OK: false,
			Problem: fmt.Sprintf("required source/scripts/config paths are missing: %s", strings.Join(missing, ", ")),
			Fix:     "restore the missing paths from the AgentVault candidate checkout, then re-run 'agentvault up --check'"}
	}
	return preflightCheck{Name: "required source layout", OK: true}
}

func checkExternalBinaries(missing []string) preflightCheck {
	if len(missing) > 0 {
		return preflightCheck{Name: "external CLI/MCP binaries", OK: false,
			Problem: fmt.Sprintf("external binaries are missing or were built inside the repository: %s", strings.Join(missing, ", ")),
			Fix:     "run './scripts/install-agentvault.sh', follow its PATH instruction, then re-run 'agentvault up --check'"}
	}
	return preflightCheck{Name: "external CLI/MCP binaries", OK: true}
}

func checkMCPClient(client, output string, err error) preflightCheck {
	name := "chosen supported MCP client"
	if !isValidMCPClient(client) {
		return preflightCheck{Name: name, OK: false, Problem: fmt.Sprintf("unsupported MCP client %q", client),
			Fix: "pass --mcp-client claude, codex, or cursor"}
	}
	if err != nil || strings.TrimSpace(output) == "" {
		return preflightCheck{Name: name, OK: false,
			Problem: fmt.Sprintf("chosen MCP client %q is not executable or has no readable version: %v", client, err),
			Fix:     fmt.Sprintf("install %s, ensure '%s' is on PATH, then re-run 'agentvault up --check --mcp-client %s'", client, client, client)}
	}
	return preflightCheck{Name: name, OK: true}
}

func checkRequiredPorts(occupied []int) preflightCheck {
	if len(occupied) > 0 {
		parts := make([]string, len(occupied))
		for i, port := range occupied {
			parts[i] = strconv.Itoa(port)
		}
		return preflightCheck{Name: "required ports", OK: false,
			Problem: fmt.Sprintf("required local ports are occupied: %s", strings.Join(parts, ", ")),
			Fix:     fmt.Sprintf("stop the processes listening on ports %s (for example: 'lsof -nP -iTCP:<port> -sTCP:LISTEN'), then re-run 'agentvault up --check'", strings.Join(parts, ", "))}
	}
	return preflightCheck{Name: "required ports", OK: true}
}

// runPreflight is ONB-02's orchestration: run every check, in the brief's
// own order (Docker, key, tunnel, creds), and report all of them — mirrors
// runDoctor's "name every problem at once, not just the first" shape.
func runPreflight(ctx context.Context, pc prereqChecker, tunnelMode string, mcpClients ...string) preflightReport {
	mcpClient := "claude"
	if len(mcpClients) > 0 && mcpClients[0] != "" {
		mcpClient = mcpClients[0]
	}
	funded, addr, err := pc.KeyFunded(ctx)
	selectedTunnel, tunnelCheck := checkTunnelMode(tunnelMode, pc.ExecutableAvailable("cloudflared"), pc.ExecutableAvailable("ngrok"))
	if tunnelCheck.OK && selectedTunnel != "none" {
		version, versionErr := pc.ToolVersion(ctx, selectedTunnel)
		if versionErr != nil || strings.TrimSpace(version) == "" {
			tunnelCheck = preflightCheck{Name: "tunnel tool/version", OK: false,
				Problem: fmt.Sprintf("selected tunnel tool %q has no readable version: %v", selectedTunnel, versionErr),
				Fix:     fmt.Sprintf("install or update %s, ensure it is on PATH, then re-run 'agentvault up --check'", selectedTunnel)}
		} else {
			tunnelCheck.Name = "tunnel tool/version"
		}
	} else {
		tunnelCheck.Name = "tunnel tool/version"
	}
	var ngrokProbeCheck *preflightCheck
	if selectedTunnel == "ngrok" {
		check := checkNgrokTunnelProbe(pc.NgrokTunnelProbe(ctx))
		ngrokProbeCheck = &check
	}
	goVersion, goErr := pc.ToolVersion(ctx, "go")
	forgeVersion, forgeErr := pc.ToolVersion(ctx, "forge")
	castVersion, castErr := pc.ToolVersion(ctx, "cast")
	dockerVersion, dockerErr := pc.ToolVersion(ctx, "docker")
	composeVersion, composeErr := pc.DockerComposeVersion(ctx)
	nodeVersion, nodeErr := pc.ToolVersion(ctx, "node")
	npmVersion, npmErr := pc.ToolVersion(ctx, "npm")
	npxVersion, npxErr := pc.ToolVersion(ctx, "npx")
	curlVersion, curlErr := pc.ToolVersion(ctx, "curl")
	jqVersion, jqErr := pc.ToolVersion(ctx, "jq")
	mcpVersion, mcpErr := pc.ToolVersion(ctx, mcpClient)
	checks := []preflightCheck{
		checkToolVersion("Go version", "go", goVersion, "1.25.1", "install Go 1.25.1+ from https://go.dev/dl/, then re-run 'agentvault up --check'", goErr),
		checkToolVersion("forge version", "forge", forgeVersion, "1.3.2", "install Foundry 1.3.2+ from https://getfoundry.sh/, run 'foundryup', then re-run 'agentvault up --check'", forgeErr),
		checkToolVersion("cast version", "cast", castVersion, "1.3.2", "install Foundry 1.3.2+ from https://getfoundry.sh/, run 'foundryup', then re-run 'agentvault up --check'", castErr),
		checkToolVersion("Docker engine version", "docker", dockerVersion, "20.10.0", "install/update Docker Desktop (Docker engine 20.10+), then re-run 'agentvault up --check'", dockerErr),
		checkDockerComposeVersion(composeVersion, composeErr),
		checkDockerRunning(pc.DockerRunning(ctx)),
		checkKeyFunded(funded, addr, err),
		tunnelCheck,
		checkIndexerCreds(pc.IndexerCredsConfigured()),
		checkIndexerDBUsable(pc.IndexerDBUsable(ctx)),
		checkReferenceServer(pc.ReferenceServerReady(ctx)),
		checkFoundryProject(pc.FoundryProjectReady(ctx)),
		checkToolVersion("Node version", "node", nodeVersion, "22.0.0", "install Node.js 22+ (including npm/npx), then re-run 'agentvault up --check'", nodeErr),
		checkToolVersion("npm version", "npm", npmVersion, "9.0.0", "install/update npm 9+ with Node.js 22+, then re-run 'agentvault up --check'", npmErr),
		checkToolVersion("npx version", "npx", npxVersion, "9.0.0", "install/update npx 9+ with Node.js 22+, then re-run 'agentvault up --check'", npxErr),
		checkUsableTool("curl availability/version", "curl", curlVersion, "install curl, ensure 'curl' is on PATH, then re-run 'agentvault up --check'", curlErr),
		checkUsableTool("jq availability/version", "jq", jqVersion, "install jq, ensure 'jq' is on PATH, then re-run 'agentvault up --check'", jqErr),
		checkRequiredLayout(pc.RequiredLayoutMissing()),
		checkExternalBinaries(pc.ExternalBinariesMissing()),
		checkMCPClient(mcpClient, mcpVersion, mcpErr),
		checkRequiredPorts(pc.OccupiedPorts(selectedTunnel)),
	}
	if ngrokProbeCheck != nil {
		checks = append(checks[:8], append([]preflightCheck{*ngrokProbeCheck}, checks[8:]...)...)
	}
	ok := true
	for _, c := range checks {
		if !c.OK {
			ok = false
		}
	}
	return preflightReport{OK: ok, Checks: checks}
}

// systemPrereqChecker is the production prereqChecker: really runs `docker
// info`, really dials rpcURL to read a balance, really calls
// exec.LookPath, really stats indexerTomlRelPath under repoRoot. repoRoot
// may be "" (repo root not found) — IndexerCredsConfigured then simply
// reports false, which surfaces through checkIndexerCreds' own message.
type systemPrereqChecker struct {
	rpcURL   string
	repoRoot string
	ownerKey *ecdsa.PrivateKey
}

var errMalformedDeploymentKey = errors.New("malformed Owner private key")

func (c *systemPrereqChecker) DockerRunning(ctx context.Context) bool {
	cmd := exec.CommandContext(ctx, "docker", "info")
	return cmd.Run() == nil
}

func (c *systemPrereqChecker) KeyFunded(ctx context.Context) (bool, string, error) {
	if c.ownerKey == nil {
		return false, "", nil
	}
	address := crypto.PubkeyToAddress(c.ownerKey.PublicKey)

	client, err := ethclient.DialContext(ctx, c.rpcURL)
	if err != nil {
		return false, address.Hex(), fmt.Errorf("dial %s: %w", c.rpcURL, err)
	}
	defer client.Close()
	balance, err := client.BalanceAt(ctx, address, nil)
	if err != nil {
		return false, address.Hex(), fmt.Errorf("read balance: %w", err)
	}
	return balance.Sign() > 0, address.Hex(), nil
}

func (c *systemPrereqChecker) ExecutableAvailable(tool string) bool {
	_, err := exec.LookPath(tool)
	return err == nil
}

type indexerConfig struct {
	InitialSigningPolicyOffset int `toml:"initial_signing_policy_offset"`
	ChainID                    int `toml:"chain_id"`
	DB                         struct {
		Host       string `toml:"host"`
		Port       int    `toml:"port"`
		Database   string `toml:"database"`
		Username   string `toml:"username"`
		Password   string `toml:"password"`
		LogQueries bool   `toml:"log_queries"`
	} `toml:"db"`
}

func loadIndexerConfig(path string) (indexerConfig, error) {
	var cfg indexerConfig
	_, err := toml.DecodeFile(path, &cfg)
	return cfg, err
}

func (c *systemPrereqChecker) IndexerCredsConfigured() bool {
	if c.repoRoot == "" {
		return false
	}
	actual, err := loadIndexerConfig(filepath.Join(c.repoRoot, indexerTomlRelPath))
	if err != nil {
		return false
	}
	canonical, err := loadIndexerConfig(filepath.Join(c.repoRoot, indexerTomlTemplateRelPath))
	if err != nil {
		return false
	}
	return actual == canonical && actual.ChainID == 114 && actual.InitialSigningPolicyOffset == 0 &&
		actual.DB.Host != "" && actual.DB.Port > 0 && actual.DB.Database != "" &&
		actual.DB.Username != "" && actual.DB.Password != ""
}

func (c *systemPrereqChecker) ToolVersion(ctx context.Context, tool string) (string, error) {
	if _, err := exec.LookPath(tool); err != nil {
		return "", err
	}
	versionArg := "--version"
	if tool == "go" {
		versionArg = "version"
	}
	output, err := exec.CommandContext(ctx, tool, versionArg).CombinedOutput()
	if err != nil {
		return strings.TrimSpace(string(output)), err
	}
	return strings.TrimSpace(string(output)), nil
}

func (c *systemPrereqChecker) NgrokTunnelProbe(ctx context.Context) error {
	probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	cmd := exec.CommandContext(probeCtx, "ngrok", "http", "http://127.0.0.1:9", "--log", "stdout", "--log-format", "json", "--inspect=false")
	cmd.WaitDelay = time.Second
	outputReader, outputWriter, err := os.Pipe()
	if err != nil {
		return fmt.Errorf("create output pipe: %w", err)
	}
	defer outputReader.Close()
	cmd.Stdout = outputWriter
	cmd.Stderr = outputWriter
	if err := cmd.Start(); err != nil {
		_ = outputWriter.Close()
		return fmt.Errorf("start ngrok tunnel probe: %w", err)
	}
	_ = outputWriter.Close()

	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()

	var output strings.Builder
	started := false
	scanner := bufio.NewScanner(outputReader)
	for scanner.Scan() {
		line := scanner.Text()
		if output.Len() < 4096 {
			if output.Len() > 0 {
				output.WriteByte('\n')
			}
			output.WriteString(line)
		}
		if strings.Contains(strings.ToLower(line), "started tunnel") {
			started = true
			cancel()
			break
		}
	}
	if started {
		_ = outputReader.Close()
		<-waited
		return nil
	}
	waitErr := <-waited
	if scanErr := scanner.Err(); scanErr != nil && !errors.Is(scanErr, os.ErrClosed) {
		return fmt.Errorf("read ngrok tunnel probe output: %w", scanErr)
	}
	detail := strings.TrimSpace(output.String())
	if detail == "" {
		detail = fmt.Sprint(waitErr)
	}
	if errors.Is(probeCtx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("timed out waiting for ngrok's started tunnel marker: %s", detail)
	}
	return fmt.Errorf("ngrok exited before the started tunnel marker: %s", detail)
}

func (c *systemPrereqChecker) DockerComposeVersion(ctx context.Context) (string, error) {
	output, err := exec.CommandContext(ctx, "docker", "compose", "version").CombinedOutput()
	return strings.TrimSpace(string(output)), err
}

func (c *systemPrereqChecker) IndexerDBUsable(ctx context.Context) error {
	if c.repoRoot == "" {
		return errors.New("repository root unavailable")
	}
	cfg, err := loadIndexerConfig(filepath.Join(c.repoRoot, indexerTomlRelPath))
	if err != nil {
		return fmt.Errorf("read canonical config: %w", err)
	}
	dsn := fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?timeout=3s&readTimeout=3s&writeTimeout=3s",
		cfg.DB.Username, cfg.DB.Password, cfg.DB.Host, cfg.DB.Port, cfg.DB.Database)
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return fmt.Errorf("open configured database: %w", err)
	}
	defer db.Close()
	pingCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		return fmt.Errorf("ping %s:%d/%s: %w", cfg.DB.Host, cfg.DB.Port, cfg.DB.Database, err)
	}
	return nil
}

func (c *systemPrereqChecker) ReferenceServerReady(ctx context.Context) error {
	if c.repoRoot == "" {
		return errors.New("repository root unavailable")
	}
	args := []string{filepath.Join(c.repoRoot, x402SetupRelPath), "--check"}
	if override := strings.TrimSpace(os.Getenv("SERVER_REPO")); override != "" {
		args = append(args, "--repo", override)
	}
	output, err := exec.CommandContext(ctx, "bash", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s", strings.TrimSpace(string(output)))
	}
	return nil
}

func (c *systemPrereqChecker) FoundryProjectReady(ctx context.Context) error {
	if c.repoRoot == "" {
		return errors.New("repository root unavailable")
	}
	output, err := exec.CommandContext(ctx, "bash", filepath.Join(c.repoRoot, contractSetupRelPath), "--check").CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s", strings.TrimSpace(string(output)))
	}
	return nil
}

func (c *systemPrereqChecker) RequiredLayoutMissing() []string {
	if c.repoRoot == "" {
		return append([]string(nil), requiredUpLayout...)
	}
	var missing []string
	for _, rel := range requiredUpLayout {
		if _, err := os.Stat(filepath.Join(c.repoRoot, rel)); err != nil {
			missing = append(missing, rel)
		}
	}
	return missing
}

func pathWithin(path, root string) bool {
	pathAbs, pathErr := filepath.Abs(path)
	rootAbs, rootErr := filepath.Abs(root)
	if pathErr != nil || rootErr != nil {
		return false
	}
	rel, err := filepath.Rel(rootAbs, pathAbs)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (c *systemPrereqChecker) ExternalBinariesMissing() []string {
	var missing []string
	current, err := os.Executable()
	if err != nil || c.repoRoot == "" || pathWithin(current, c.repoRoot) {
		missing = append(missing, "agentvault (external user bin directory)")
	}
	mcpPath, err := exec.LookPath("agentvault-mcp")
	if err != nil || c.repoRoot == "" || pathWithin(mcpPath, c.repoRoot) {
		missing = append(missing, "agentvault-mcp (external user bin directory)")
	}
	return missing
}

func (c *systemPrereqChecker) OccupiedPorts(tunnelMode string) []int {
	ports := []int{3402, 3403, 6674, 8790}
	if tunnelMode == "ngrok" {
		ports = append(ports, 4040)
	}
	var occupied []int
	for _, port := range ports {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 150*time.Millisecond)
		if err == nil {
			occupied = append(occupied, port)
			_ = conn.Close()
		}
	}
	return occupied
}

// ---- Orchestration seam (invoking scripts/agentvault-up.sh) -----------

// upResult is exactly what scripts/agentvault-up.sh reports (as JSON,
// written to the --result-file path 'up' passes it) on a successful
// bring-up: every value Instance needs, plus the four health signals the
// script's OWN health-wait loops already established (x402-server.sh's
// :3402/health poll, the gateway's :8790 reachability poll,
// start-services.sh's own :6674/info wait, and post-build.sh's
// register-tee-to-PRODUCTION poll) — 'up' trusts these rather than
// re-probing live infrastructure a second time from Go (which would just
// be a second, redundant network dependency on top of the script's own;
// Task 8 re-verifies live end to end).
type upResult struct {
	RPCURL     string `json:"rpcUrl"`
	ProxyURL   string `json:"proxyUrl"`
	GatewayURL string `json:"gatewayUrl"`
	ServerURL  string `json:"serverUrl"`

	Vault         string `json:"vault"`
	USDT0         string `json:"usdt0"`
	Facilitator   string `json:"facilitator"`
	ActiveMachine string `json:"activeMachine"`

	Network      string `json:"network"`
	Scheme       string `json:"scheme"`
	TokenName    string `json:"tokenName"`
	TokenVersion string `json:"tokenVersion"`

	ChainID int64 `json:"chainId"`

	ServerHealthy     bool `json:"serverHealthy"`
	GatewayHealthy    bool `json:"gatewayHealthy"`
	ProxyHealthy      bool `json:"proxyHealthy"`
	MachineProduction bool `json:"machineProduction"`
	Reused            bool `json:"reused"`
}

// upHealthSummary is the health-summary half of 'up'`s output. Reused is
// authoritative script output: true only when the shell actually skipped
// Phase A using complete deployment metadata, never inferred from --reuse.
type upHealthSummary struct {
	ServerHealthy     bool `json:"serverHealthy"`
	GatewayHealthy    bool `json:"gatewayHealthy"`
	ProxyHealthy      bool `json:"proxyHealthy"`
	MachineProduction bool `json:"machineProduction"`
	Reused            bool `json:"reused"`
}

func healthSummaryFromUpResult(res upResult) upHealthSummary {
	return upHealthSummary{
		ServerHealthy:     res.ServerHealthy,
		GatewayHealthy:    res.GatewayHealthy,
		ProxyHealthy:      res.ProxyHealthy,
		MachineProduction: res.MachineProduction,
		Reused:            res.Reused,
	}
}

func instanceFromUpResult(res upResult) Instance {
	return Instance{
		RPCURL:        res.RPCURL,
		ProxyURL:      res.ProxyURL,
		GatewayURL:    res.GatewayURL,
		ServerURL:     res.ServerURL,
		Vault:         res.Vault,
		USDT0:         res.USDT0,
		Facilitator:   res.Facilitator,
		ActiveMachine: res.ActiveMachine,
		Network:       res.Network,
		Scheme:        res.Scheme,
		TokenName:     res.TokenName,
		TokenVersion:  res.TokenVersion,
		ChainID:       res.ChainID,
	}
}

// upRunner is the seam over "actually run the orchestration": Run brings up
// the full stack (Docker, forge/cast deploys, extension+machine
// registration — everything scripts/agentvault-up.sh composes) and reports
// what it produced. Production (scriptUpRunner) shells out to
// scripts/agentvault-up.sh; tests inject a fake that returns a canned
// upResult with NO subprocess, NO chain, NO Docker (the brief: "mock the
// shell result").
type upRunner interface {
	Run(ctx context.Context, reuse bool) (upResult, error)
}

// scriptUpRunner is the production upRunner: invokes scriptPath (resolved
// to repoRoot/scripts/agentvault-up.sh — see findRepoRoot) with a
// --result-file pointing at a fresh temp file, streams the script's own
// stdout/stderr straight through (so a developer watching 'agentvault up'
// sees the exact same live progress — docker build output, forge/cast
// receipts, register-tee polling — as running the script directly), and on
// a zero exit parses that temp file as upResult. Reading the result from a
// FILE rather than scraping stdout is deliberate: stdout carries a lot of
// third-party tool chatter (docker, forge, go run) that would make
// "which line is the actual result" fragile to parse; a dedicated file has
// exactly one writer and one well-defined shape.
type scriptUpRunner struct {
	scriptPath         string
	stdout, stderr     io.Writer
	ownerKey           *ecdsa.PrivateKey
	serviceSecretsPath string
	rpcURL             string
	funder             nativeFunder
}

// newScriptUpRunner resolves scriptPath under repoRoot and fails clearly
// (ONB-02) if it isn't there — e.g. 'agentvault up' run from outside the
// repo checkout, or a checkout that predates this task.
func newScriptUpRunner(repoRoot string, stdout, stderr io.Writer) (*scriptUpRunner, error) {
	if repoRoot == "" {
		return nil, fmt.Errorf("could not locate %s — run 'agentvault up' from inside your agent-vault repo checkout", upScriptRelPath)
	}
	path := filepath.Join(repoRoot, upScriptRelPath)
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("%s not found under %s", upScriptRelPath, repoRoot)
	}
	return &scriptUpRunner{scriptPath: path, stdout: stdout, stderr: stderr}, nil
}

func (r *scriptUpRunner) Run(ctx context.Context, reuse bool) (upResult, error) {
	if r.ownerKey == nil {
		return upResult{}, errors.New("Owner key is required for orchestration")
	}
	secrets, err := loadOrCreateServiceSecrets(r.serviceSecretsPath, crypto.GenerateKey)
	if err != nil {
		return upResult{}, fmt.Errorf("prepare service identities: %w", err)
	}
	ownerAddress := crypto.PubkeyToAddress(r.ownerKey.PublicKey)
	if err := secrets.validate(ownerAddress); err != nil {
		return upResult{}, err
	}
	gatewayKey, vendorKey, err := secrets.keys()
	if err != nil {
		return upResult{}, err
	}
	funder := r.funder
	var client *ethclient.Client
	if funder == nil {
		client, err = ethclient.DialContext(ctx, r.rpcURL)
		if err != nil {
			return upResult{}, fmt.Errorf("dial service funding RPC: %w", err)
		}
		defer client.Close()
		funder = &ethNativeFunder{client: client, chainID: big.NewInt(114)}
	}
	if err := ensureServiceFunding(ctx, funder, r.ownerKey, []common.Address{crypto.PubkeyToAddress(gatewayKey.PublicKey), crypto.PubkeyToAddress(vendorKey.PublicKey)}, serviceGasTargetWei); err != nil {
		return upResult{}, err
	}
	tmp, err := os.CreateTemp("", "agentvault-up-result-*.json")
	if err != nil {
		return upResult{}, fmt.Errorf("create result temp file: %w", err)
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpPath)

	args := []string{"--result-file", tmpPath}
	if reuse {
		args = append(args, "--reuse")
	}
	cmd := exec.CommandContext(ctx, r.scriptPath, args...)
	cmd.Stdout = r.stdout
	cmd.Stderr = r.stderr
	ownerBytes := crypto.FromECDSA(r.ownerKey)
	encoded := make([]byte, 2+hex.EncodedLen(len(ownerBytes))+1)
	copy(encoded, "0x")
	hex.Encode(encoded[2:len(encoded)-1], ownerBytes)
	encoded[len(encoded)-1] = '\n'
	for i := range ownerBytes {
		ownerBytes[i] = 0
	}
	cmd.Stdin = bytes.NewReader(encoded)
	cmd.Env = append(scrubbedForegroundEnv(),
		"AGENTVAULT_SERVICE_SECRETS_PATH="+r.serviceSecretsPath,
		"CHAIN_URL="+r.rpcURL,
	)
	if err := cmd.Run(); err != nil {
		for i := range encoded {
			encoded[i] = 0
		}
		return upResult{}, fmt.Errorf("%s: %w", upScriptRelPath, err)
	}
	for i := range encoded {
		encoded[i] = 0
	}

	data, err := os.ReadFile(tmpPath)
	if err != nil {
		return upResult{}, fmt.Errorf("read orchestration result %s: %w", tmpPath, err)
	}
	var res upResult
	if err := json.Unmarshal(data, &res); err != nil {
		return upResult{}, fmt.Errorf("parse orchestration result: %w", err)
	}
	return res, nil
}

// findRepoRoot walks up from start looking for upScriptRelPath, mirroring
// every shell script in scripts/ own self-location
// (`cd "$(dirname "${BASH_SOURCE[0]}")/.."`) — except a Go binary has no
// "my own path is inside the repo" guarantee (it may be `go install`ed
// onto $PATH), so this walks up from the CURRENT WORKING DIRECTORY instead,
// the same assumption `git` itself makes (run it from inside your
// checkout).
func findRepoRoot(start string) (string, error) {
	dir := start
	for {
		if _, err := os.Stat(filepath.Join(dir, upScriptRelPath)); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("could not find %s above %s", upScriptRelPath, start)
		}
		dir = parent
	}
}

// ---- runUp / orchestrateUp (the pure, unit-tested orchestration) ------

// runUp always invokes the shell orchestration. The reuse flag asks the
// shell to skip Phase A when its deployment metadata is complete; Phase B
// must still restart services, refresh the tunnel, and register/pin the
// machine. The script result is authoritative and replaces any old Instance.
func runUp(ctx context.Context, ur upRunner, instPath string, reuse bool) (Instance, upHealthSummary, error) {
	res, err := ur.Run(ctx, reuse)
	if err != nil {
		return Instance{}, upHealthSummary{}, err
	}
	inst := instanceFromUpResult(res)
	if err := inst.Save(instPath); err != nil {
		return Instance{}, upHealthSummary{}, fmt.Errorf("write instance config: %w", err)
	}
	return inst, healthSummaryFromUpResult(res), nil
}

// upOutcome is orchestrateUp's full result — always carries the preflight
// report (so 'up' and 'up --check' can both print it); Instance/Health are
// nil under --check, under a failed preflight, or under an orchestration
// failure (nothing to report — see orchestrateUp).
type upOutcome struct {
	Preflight preflightReport
	Instance  *Instance
	Health    *upHealthSummary
}

// orchestrateUp is the single pure entry point 'up' and 'up --check' both
// drive (via runUpCmd) and both named acceptance tests exercise directly:
//
//   - TestUp_PreflightNamesMissing calls this with every prereqChecker
//     check false/absent and asserts ur is invoked 0 times — provable here
//     because ur.Run is only ever reached past the `!report.OK` and
//     `check` early returns below.
//   - TestUp_WritesInstanceConfig calls this with every check true and a
//     canned upRunner and asserts the written Instance + health summary.
//
// check stops right after preflight (ONB-02: "up --check ... starts
// nothing") whether or not preflight passed. A failed preflight ALSO stops
// before ur is ever touched even when check is false — 'agentvault up'
// itself fails fast on a missing prerequisite, it does not attempt a
// doomed bring-up (mirrors control.go's runWithdraw rejecting an
// over-balance amount before ever calling the send seam).
func orchestrateUp(ctx context.Context, pc prereqChecker, ur upRunner, instPath string, check, reuse bool, tunnelMode string, mcpClients ...string) (upOutcome, error) {
	report := runPreflight(ctx, pc, tunnelMode, mcpClients...)
	out := upOutcome{Preflight: report}
	if !report.OK {
		return out, fmt.Errorf("prerequisites not met for 'agentvault up' — see the checks above")
	}
	if check {
		return out, nil
	}

	inst, health, err := runUp(ctx, ur, instPath, reuse)
	if err != nil {
		return out, err
	}
	out.Instance = &inst
	out.Health = &health
	return out, nil
}

// ---- cobra wiring -------------------------------------------------------

// upCommandResult is 'agentvault up'`s --json/human output shape.
type upCommandResult struct {
	Preflight preflightReport  `json:"preflight"`
	Instance  *Instance        `json:"instance,omitempty"`
	Health    *upHealthSummary `json:"health,omitempty"`
	Next      string           `json:"next,omitempty"`
}

func (r upCommandResult) String() string {
	var b strings.Builder
	b.WriteString(r.Preflight.String())
	if r.Instance == nil {
		return b.String()
	}
	b.WriteString("\n\n")
	if r.Health != nil && r.Health.Reused {
		b.WriteString("Reusing existing instance config (--reuse):\n")
	} else {
		b.WriteString("Instance stood up:\n")
	}
	fmt.Fprintf(&b, "  Vault:          %s\n", r.Instance.Vault)
	fmt.Fprintf(&b, "  USDT0:          %s\n", r.Instance.USDT0)
	fmt.Fprintf(&b, "  Facilitator:    %s\n", r.Instance.Facilitator)
	fmt.Fprintf(&b, "  Active machine: %s\n", r.Instance.ActiveMachine)
	fmt.Fprintf(&b, "  Proxy URL:      %s\n", r.Instance.ProxyURL)
	fmt.Fprintf(&b, "  Gateway URL:    %s\n", r.Instance.GatewayURL)
	fmt.Fprintf(&b, "  Server URL:     %s\n", r.Instance.ServerURL)
	fmt.Fprintf(&b, "  Config written: %s\n", defaultInstancePath())
	if r.Health != nil && !r.Health.Reused {
		fmt.Fprintf(&b, "\nHealth: server=%t gateway=%t proxy=%t machine-production=%t\n",
			r.Health.ServerHealthy, r.Health.GatewayHealthy, r.Health.ProxyHealthy, r.Health.MachineProduction)
	}
	b.WriteString("\nNext: agentvault monitor")
	return b.String()
}

func runUpCmd(cmd *cobra.Command, args []string) error {
	// ONB-12 (amended 2026-08-14): now that the global PersistentPreRunE
	// banner is gone (see main.go), 'up' is one of the disclosure's three
	// remaining surfaces (with --help and the README) and must print the
	// FULL simulatedBanner itself, first, unconditionally — before
	// preflight, before --check, before any failure path — or the
	// disclosure silently disappears from 'agentvault up' entirely.
	fmt.Fprintln(cmd.ErrOrStderr(), simulatedBanner)

	check, _ := cmd.Flags().GetBool("check")
	reuse, _ := cmd.Flags().GetBool("reuse")
	mcpClient, _ := cmd.Flags().GetString("mcp-client")

	rpcURL := os.Getenv("CHAIN_URL")
	if rpcURL == "" {
		rpcURL = defaultCoston2RPCURL
	}

	cwd, err := os.Getwd()
	if err != nil {
		failWith(fmt.Sprintf("determine working directory: %v", err), "re-run from inside your agent-vault repo checkout")
		return nil
	}
	repoRoot, _ := findRepoRoot(cwd) // "" is fine — surfaces via the indexer-creds check and (if !check) newScriptUpRunner below.
	if repoRoot != "" {
		if err := rejectRepoPrivateKeys(repoRoot); err != nil {
			failWith(err.Error(), "keep only DEPLOYMENT_PRIVATE_KEY in the private root .env; use dedicated service keys elsewhere")
			return nil
		}
	}
	ownerKey, err := loadOwnerPrivateKey(repoRoot)
	if err != nil {
		failWith(fmt.Sprintf("read Owner key: %v", err), "put DEPLOYMENT_PRIVATE_KEY in the private root .env and run 'chmod 600 .env'; do not export or source it")
		return nil
	}

	pc := &systemPrereqChecker{rpcURL: rpcURL, repoRoot: repoRoot, ownerKey: ownerKey}

	var ur upRunner
	if !check {
		sr, err := newScriptUpRunner(repoRoot, cmd.OutOrStdout(), cmd.ErrOrStderr())
		if err != nil {
			failWith(err.Error(), "run 'agentvault up' from inside your agent-vault repo checkout")
			return nil
		}
		sr.ownerKey = ownerKey
		sr.serviceSecretsPath = defaultServiceSecretsPath()
		sr.rpcURL = rpcURL
		ur = sr
	}

	outcome, err := orchestrateUp(cmd.Context(), pc, ur, defaultInstancePath(), check, reuse, os.Getenv("AGENTVAULT_TUNNEL"), mcpClient)
	if err != nil {
		emit(upCommandResult{Preflight: outcome.Preflight, Instance: outcome.Instance, Health: outcome.Health})
		if !outcome.Preflight.OK {
			failWith("prerequisites are not met for 'agentvault up'", "address each 'fix' line above, then re-run 'agentvault up --check' to confirm, or 'agentvault up' to proceed")
		} else {
			failWith(fmt.Sprintf("stand up the stack: %v", err), "check the output above and re-run 'agentvault up'; '--reuse' requests Phase-A reuse only from validated config/extension.env, always runs Phase B, and warns then performs a fresh deployment that spends testnet gas with reused=false when reuse state is missing or invalid")
		}
		return nil
	}

	emit(upCommandResult{Preflight: outcome.Preflight, Instance: outcome.Instance, Health: outcome.Health, Next: "agentvault monitor"})
	return nil
}
