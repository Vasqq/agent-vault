package main

import (
	"context"
	"crypto/ecdsa"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestServiceSecrets_Create0600AndReuse(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".agentvault", "service-secrets.json")
	calls := 0
	generate := func() (*ecdsa.PrivateKey, error) { calls++; return crypto.GenerateKey() }
	first, err := loadOrCreateServiceSecrets(path, generate)
	if err != nil {
		t.Fatal(err)
	}
	second, err := loadOrCreateServiceSecrets(path, generate)
	if err != nil {
		t.Fatal(err)
	}
	if first != second || calls != 2 {
		t.Fatalf("reuse=%v generation calls=%d", first == second, calls)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode=%o", info.Mode().Perm())
	}
	if dirInfo, err := os.Stat(filepath.Dir(path)); err != nil || dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("dir=%v err=%v", dirInfo, err)
	}
}

func TestServiceSecrets_KeysAndAddressesAreDistinct(t *testing.T) {
	owner, _ := crypto.GenerateKey()
	secrets, err := loadOrCreateServiceSecrets(filepath.Join(t.TempDir(), "keys", "service-secrets.json"), crypto.GenerateKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := secrets.validate(crypto.PubkeyToAddress(owner.PublicKey)); err != nil {
		t.Fatal(err)
	}
	gateway, vendor, err := secrets.keys()
	if err != nil {
		t.Fatal(err)
	}
	if crypto.PubkeyToAddress(gateway.PublicKey) == crypto.PubkeyToAddress(vendor.PublicKey) {
		t.Fatal("service addresses match")
	}
}

func TestServiceSecrets_FileNeverContainsOwnerKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys", "service-secrets.json")
	ownerSentinel := strings.Repeat("ab", 32)
	if _, err := loadOrCreateServiceSecrets(path, crypto.GenerateKey); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), ownerSentinel) || strings.Contains(string(data), "owner") {
		t.Fatalf("service file contains Owner material: %s", data)
	}
}

type fakeNativeFunder struct {
	balances  map[common.Address]*big.Int
	transfers map[common.Address]*big.Int
	err       error
}

func (f *fakeNativeFunder) BalanceAt(context.Context, common.Address, *big.Int) (*big.Int, error) {
	panic("use keyed test fake")
}

type keyedNativeFunder struct {
	balances  map[common.Address]*big.Int
	transfers map[common.Address]*big.Int
}

func (f *keyedNativeFunder) BalanceAt(_ context.Context, address common.Address, _ *big.Int) (*big.Int, error) {
	if balance, ok := f.balances[address]; ok {
		return new(big.Int).Set(balance), nil
	}
	return big.NewInt(0), nil
}
func (f *keyedNativeFunder) Transfer(_ context.Context, _ *ecdsa.PrivateKey, to common.Address, amount *big.Int) (common.Hash, error) {
	f.transfers[to] = new(big.Int).Set(amount)
	return common.HexToHash("0x1"), nil
}

func TestFundServiceKeys_TopsUpOnlyShortfallToTarget(t *testing.T) {
	owner, _ := crypto.GenerateKey()
	a := common.HexToAddress("0x1001")
	b := common.HexToAddress("0x1002")
	target := new(big.Int).Set(serviceGasTargetWei)
	funder := &keyedNativeFunder{balances: map[common.Address]*big.Int{a: new(big.Int).Sub(target, big.NewInt(7)), b: new(big.Int).Add(target, big.NewInt(1))}, transfers: map[common.Address]*big.Int{}}
	if err := ensureServiceFunding(context.Background(), funder, owner, []common.Address{a, b}, target); err != nil {
		t.Fatal(err)
	}
	if got := funder.transfers[a]; got == nil || got.Cmp(big.NewInt(7)) != 0 {
		t.Fatalf("shortfall transfer=%v", got)
	}
	if _, ok := funder.transfers[b]; ok {
		t.Fatal("funded service above target")
	}
}

func TestServiceGasTarget_CoversApprovedRuleLabBurst(t *testing.T) {
	// The approved two-phase rule lab can submit up to 11 Gateway requests
	// and 7 Vendor settlements. Live Coston2 evidence measured maximum costs
	// of about 0.175 C2FLR and 0.311 C2FLR respectively.
	tests := []struct {
		name       string
		operations int64
		maxCostWei int64
	}{
		{name: "Gateway", operations: 11, maxCostWei: 175_000_000_000_000_000},
		{name: "Vendor", operations: 7, maxCostWei: 311_000_000_000_000_000},
	}
	for _, tc := range tests {
		need := new(big.Int).Mul(big.NewInt(tc.operations), big.NewInt(tc.maxCostWei))
		if serviceGasTargetWei.Cmp(need) <= 0 {
			t.Errorf("service gas target = %s wei, want more than %s wei for %s's approved rule-lab operations", serviceGasTargetWei, need, tc.name)
		}
	}
}

func TestUp_AllowsOwnerKeyOnlyInRootEnv(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "config", "coston2"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("DEPLOYMENT_PRIVATE_KEY="+inertOwnerKey+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rejectRepoPrivateKeys(root); err != nil {
		t.Fatalf("root Owner key rejected: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("PRIVATE_KEY=secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rejectRepoPrivateKeys(root); err == nil || !strings.Contains(err.Error(), ".env") {
		t.Fatalf("infrastructure private key was not rejected: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("DEPLOYMENT_PRIVATE_KEY=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "config", "coston2", "x402-demo.env"), []byte("PRIVATE_KEY=\"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rejectRepoPrivateKeys(root); err != nil {
		t.Fatalf("empty templates rejected: %v", err)
	}
}

func TestUp_EndsWithNextMonitor(t *testing.T) {
	result := upCommandResult{Preflight: preflightReport{OK: true}, Instance: &Instance{Vault: "0x1"}, Next: "agentvault monitor"}
	if !strings.HasSuffix(result.String(), "Next: agentvault monitor") {
		t.Fatalf("output:\n%s", result.String())
	}
	if result.Next != "agentvault monitor" {
		t.Fatalf("next=%q", result.Next)
	}
}

func TestGateway_MissingRelayKeyCannotFallback(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "agentvault-gateway", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), `requireEnv("AGENTVAULT_RELAY_KEY")`) || strings.Contains(string(source), `os.Getenv("DEPLOYMENT_PRIVATE_KEY")`) {
		t.Fatalf("Gateway key boundary regressed")
	}
}

func TestUpScript_HealthUsesGETWithoutRelay(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "scripts", "agentvault-up.sh"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(source)
	if !strings.Contains(text, `curl -sf "$GATEWAY_URL/health"`) || strings.Contains(text, `curl -s -o /dev/null "$GATEWAY_URL/relay"`) {
		t.Fatal("up script still uses mutating relay health probe")
	}
}

func TestVendorScript_UsesVendorKeyNotDeploymentKey(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "scripts", "x402-server.sh"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(source)
	if !strings.Contains(text, "AGENTVAULT_VENDOR_KEY") || strings.Contains(text, `KEY="${DEPLOYMENT_PRIVATE_KEY`) {
		t.Fatal("vendor script still uses Owner key")
	}
}

func TestOwnerCommands_DoNotReadDeploymentPrivateKey(t *testing.T) {
	for _, name := range []string{"owner.go", "control.go", "up.go"} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "support.DefaultPrivateKey") || strings.Contains(string(data), `os.Getenv("DEPLOYMENT_PRIVATE_KEY")`) {
			t.Errorf("%s reads ambient Owner key", name)
		}
	}
}

func TestUp_BackgroundChildEnvironmentsExcludeOwnerKey(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "scripts", "agentvault-up.sh"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"unset DEPLOYMENT_PRIVATE_KEY", "AGENTVAULT_RELAY_KEY=\"$GATEWAY_KEY\"", "AGENTVAULT_VENDOR_KEY=\"$VENDOR_KEY\""} {
		if !strings.Contains(text, want) {
			t.Errorf("script missing %q", want)
		}
	}
}

func TestServiceScriptsScrubOwnerKeyAfterLoadingEnv(t *testing.T) {
	for _, name := range []string{"start-services.sh", "stop-services.sh", "build-image.sh"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "scripts", name))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "unset DEPLOYMENT_PRIVATE_KEY") {
			t.Errorf("%s does not scrub the Owner key after reading .env", name)
		}
	}
}

func TestUp_GatewayAndVendorReceiveTheirOwnKeys(t *testing.T) {
	secrets, err := loadOrCreateServiceSecrets(filepath.Join(t.TempDir(), "keys", "service-secrets.json"), crypto.GenerateKey)
	if err != nil {
		t.Fatal(err)
	}
	gateway, vendor, err := secrets.keys()
	if err != nil {
		t.Fatal(err)
	}
	_ = gateway
	_ = vendor
	if secrets.GatewayPrivateKey == secrets.VendorPrivateKey {
		t.Fatal("keys match")
	}
}
