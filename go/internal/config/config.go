// Package config contains configuration values and defaults used by the extension.
package config

import (
	"os"
	"strconv"
	"time"
)

const (
	Version = "0.1.0"

	// OPType and OPCommand strings — must match the bytes32 constants in contracts/InstructionSender.sol.
	OPTypeKey       = "KEY"
	OPCommandUpdate = "UPDATE"
	OPCommandSign   = "SIGN"

	// AgentVault custom ops (§6.1). Routed distinctly from KEY/SIGN so the
	// authorization is built and machine-signed (via the TEE node POST /sign),
	// never with an imported application key.
	OPTypeVault         = "VAULT"
	OPCommandSetPolicy  = "SET_POLICY"
	OPCommandRequestPay = "REQUEST_PAY"

	TimeoutShutdown = 5 * time.Second
)

// Defaults — overridden by env vars in init().
var (
	ExtensionPort = 7702
	SignPort      = 7701
	ConfigPort    = 5501

	// VaultAddress is the deployed AgentVault this extension serves. It is bound
	// as `vault` into every §3 PaymentAuthorization so the Vault's settle check
	// `auth.vault == address(this)` passes. Hex "0x…"; empty until set via the
	// VAULT_ADDRESS env var (a REQUEST_PAY then yields an unsettlable auth).
	VaultAddress = ""

	// ChainID is the settlement chain id bound into the Authorization (§3:
	// chainId=114 for Coston2). Overridden by CHAIN_ID.
	ChainID int64 = 114

	// OwnerAddress is the Vault's Owner (recorded at initialization). The enclave
	// checks the loaded policy's ownerAddress equals it (ENC-04). Env OWNER_ADDRESS.
	OwnerAddress = ""

	// USDT0Address is the immutable Settlement Asset the enclave requires every
	// REQUEST_PAY's `asset` to equal (§6.1) and whose decimals drive the §6.2
	// USD conversion. Env USDT0_ADDRESS.
	USDT0Address = ""

	// USDT0Decimals is the Settlement Asset decimal profile used by the §6.2
	// deterministic USDT0→USD conversion. Coston2 MockUSDT0 = 6. Env USDT0_DECIMALS.
	USDT0Decimals = 6

	// USDT0Name and USDT0Version are the settlement token's EIP-712 domain
	// name/version (§3). The enclave binds them into the domain separator used to
	// hash the EIP-3009 authorization. Demo defaults match the reference
	// SettlementUSDT0 (`EIP712("Mock USDT0", "1")`). Env USDT0_NAME / USDT0_VERSION.
	USDT0Name    = "Mock USDT0"
	USDT0Version = "1"

	// QuarantineSeconds is the ENC-10 startup quarantine: REQUEST_PAY is refused
	// while fewer than this many seconds have elapsed since process start. Bounds
	// pre-restart in-flight authorizations. Env ENCLAVE_QUARANTINE_SECONDS.
	QuarantineSeconds int64 = 300
)

func init() {
	if v := os.Getenv("EXTENSION_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			ExtensionPort = n
		}
	}
	if v := os.Getenv("SIGN_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			SignPort = n
		}
	}
	if v := os.Getenv("CONFIG_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			ConfigPort = n
		}
	}
	if v := os.Getenv("VAULT_ADDRESS"); v != "" {
		VaultAddress = v
	}
	if v := os.Getenv("CHAIN_ID"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			ChainID = n
		}
	}
	if v := os.Getenv("OWNER_ADDRESS"); v != "" {
		OwnerAddress = v
	}
	if v := os.Getenv("USDT0_ADDRESS"); v != "" {
		USDT0Address = v
	}
	if v := os.Getenv("USDT0_DECIMALS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			USDT0Decimals = n
		}
	}
	if v := os.Getenv("USDT0_NAME"); v != "" {
		USDT0Name = v
	}
	if v := os.Getenv("USDT0_VERSION"); v != "" {
		USDT0Version = v
	}
	if v := os.Getenv("ENCLAVE_QUARANTINE_SECONDS"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			QuarantineSeconds = n
		}
	}
}
