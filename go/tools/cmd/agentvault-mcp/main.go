// Command agentvault-mcp is the MCP agent surface: a thin Go/stdio MCP server
// exposing four agent-safe tools (MCP-01) over the x402 orchestration in
// sign-extension/tools/pkg/agentpay (Task 1). It holds no signing key and
// constructs no chain transaction (MCP-02) — the separate, Owner-run Gateway
// (agentvault-gateway) does that; this process only ever POSTs an encrypted
// request to it. See docs/superpowers/specs/2026-08-04-mcp-agent-surface-design.md.
//
// STDOUT IS THE WIRE PROTOCOL. mcp.StdioTransport connects the JSON-RPC
// session directly to os.Stdin/os.Stdout, so nothing in this process may
// write to stdout except the MCP SDK itself — every diagnostic, including
// the DM-02 SIMULATED disclosure below, goes to stderr. This is also why
// this command deliberately does NOT use
// github.com/flare-foundation/go-flare-common/pkg/logger, the convention the
// other cmd/ drivers in this repo use: that logger's default console core
// writes to os.Stdout, which would silently corrupt every MCP response.
package main

import (
	"context"
	"fmt"
	"math/big"
	"os"
	"time"

	"sign-extension/tools/pkg/agentpay"

	"github.com/ethereum/go-ethereum/common"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// simulatedDisclosure is printed to stderr on startup (DM-02): this MVP
// demo runs SIMULATED — confidentiality and hardware attestation are
// simulated, and a compromised host could forge authorizations up to the
// Vault's deposited balance. Wording matches the established DM-01/02
// disclosure used elsewhere (docs/ARCHITECTURE.md's honest-claim lead;
// scripts/validate-demo.sh's closing beat) rather than inventing new phrasing.
const simulatedDisclosure = `SIMULATED demo: confidentiality and hardware attestation are simulated here` +
	` — a compromised host could read secrets and forge authorizations up to the Vault's deposited balance.` +
	` What holds in both modes: the Agent holds no payment key and sends no transaction, the Vault and the` +
	` settlement token enforce the signed terms and replay/window checks, and the Owner can pause or withdraw on-chain.`

// defaultPollTimeout is Task 0's measured real Coston2 enclave round trip
// (~8s worst case) with generous margin — the same default agentpay.Config's
// own EnclavePollTimeout doc comment references.
const defaultPollTimeout = 60 * time.Second

func main() {
	cfg, err := configFromEnv()
	if err != nil {
		fatalf("agentvault-mcp: %s", err)
	}

	fmt.Fprintln(os.Stderr, simulatedDisclosure)

	client, err := agentpay.New(cfg)
	if err != nil {
		fatalf("agentvault-mcp: agentpay.New: %s", err)
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "agentvault", Version: "0.1.0"}, nil)
	registerTools(server, client)

	fmt.Fprintf(os.Stderr, "agentvault-mcp: ready (vault=%s network=%s asset=%s)\n",
		cfg.Vault.Hex(), cfg.Network, cfg.Asset.Hex())

	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		fatalf("agentvault-mcp: server: %s", err)
	}
}

// fatalf reports a startup failure to stderr and exits — never to stdout,
// per the wire-protocol constraint documented above.
func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

// configFromEnv reads agentpay.Config from the documented AGENTVAULT_*
// environment variables (the plan's Task 2 CONFIG list).
// AGENTVAULT_CHAIN_ID/TOKEN_NAME/TOKEN_VERSION are required to build the
// EIP-712 domain agentpay.Pay needs — beyond the plan's literal Config
// sketch, flagged already in the Task 1 report. AGENTVAULT_POLL_TIMEOUT is
// optional (a Go duration string, e.g. "60s"); it defaults to
// defaultPollTimeout when unset.
func configFromEnv() (agentpay.Config, error) {
	credential, err := requireEnv("AGENTVAULT_CREDENTIAL")
	if err != nil {
		return agentpay.Config{}, err
	}
	vaultHex, err := requireEnv("AGENTVAULT_VAULT")
	if err != nil {
		return agentpay.Config{}, err
	}
	proxyURL, err := requireEnv("AGENTVAULT_PROXY_URL")
	if err != nil {
		return agentpay.Config{}, err
	}
	gatewayURL, err := requireEnv("AGENTVAULT_GATEWAY_URL")
	if err != nil {
		return agentpay.Config{}, err
	}
	rpcURL, err := requireEnv("AGENTVAULT_RPC_URL")
	if err != nil {
		return agentpay.Config{}, err
	}
	scheme, err := requireEnv("AGENTVAULT_SCHEME")
	if err != nil {
		return agentpay.Config{}, err
	}
	network, err := requireEnv("AGENTVAULT_NETWORK")
	if err != nil {
		return agentpay.Config{}, err
	}
	assetHex, err := requireEnv("AGENTVAULT_ASSET")
	if err != nil {
		return agentpay.Config{}, err
	}
	chainIDStr, err := requireEnv("AGENTVAULT_CHAIN_ID")
	if err != nil {
		return agentpay.Config{}, err
	}
	chainID, ok := new(big.Int).SetString(chainIDStr, 10)
	if !ok {
		return agentpay.Config{}, fmt.Errorf("AGENTVAULT_CHAIN_ID: invalid integer %q", chainIDStr)
	}
	tokenName, err := requireEnv("AGENTVAULT_TOKEN_NAME")
	if err != nil {
		return agentpay.Config{}, err
	}
	tokenVersion, err := requireEnv("AGENTVAULT_TOKEN_VERSION")
	if err != nil {
		return agentpay.Config{}, err
	}

	pollTimeout := defaultPollTimeout
	if raw := os.Getenv("AGENTVAULT_POLL_TIMEOUT"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return agentpay.Config{}, fmt.Errorf("AGENTVAULT_POLL_TIMEOUT: %w", err)
		}
		pollTimeout = d
	}

	return agentpay.Config{
		Credential:         credential,
		Vault:              common.HexToAddress(vaultHex),
		ProxyURL:           proxyURL,
		GatewayURL:         gatewayURL,
		RPCURL:             rpcURL,
		Scheme:             scheme,
		Network:            network,
		Asset:              common.HexToAddress(assetHex),
		EnclavePollTimeout: pollTimeout,
		ChainID:            chainID,
		TokenName:          tokenName,
		TokenVersion:       tokenVersion,
	}, nil
}

func requireEnv(key string) (string, error) {
	v := os.Getenv(key)
	if v == "" {
		return "", fmt.Errorf("%s is required", key)
	}
	return v, nil
}
