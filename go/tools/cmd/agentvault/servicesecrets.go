package main

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"strings"

	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
)

const serviceSecretsVersion = 1

// Three C2FLR covers the approved two-phase rule lab's eleven Gateway
// requests and seven Vendor settlements at the live-measured Coston2 maximum
// transaction costs, with headroom for fee movement during the lab.
var serviceGasTargetWei = big.NewInt(3_000_000_000_000_000_000)

type serviceSecrets struct {
	SchemaVersion     int    `json:"schemaVersion"`
	GatewayPrivateKey string `json:"gatewayPrivateKey"`
	VendorPrivateKey  string `json:"vendorPrivateKey"`
}

func defaultServiceSecretsPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".agentvault-service-secrets.json"
	}
	return filepath.Join(home, ".agentvault", "service-secrets.json")
}

func loadOrCreateServiceSecrets(path string, generate func() (*ecdsa.PrivateKey, error)) (serviceSecrets, error) {
	if strings.TrimSpace(path) == "" {
		return serviceSecrets{}, errors.New("service-secret path is required")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return serviceSecrets{}, fmt.Errorf("create service-secret directory: %w", err)
	}
	dirInfo, err := os.Lstat(dir)
	if err != nil || !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 || dirInfo.Mode().Perm() != 0o700 {
		return serviceSecrets{}, fmt.Errorf("service-secret directory must be a real mode-0700 directory")
	}

	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
			return serviceSecrets{}, fmt.Errorf("service-secret file must be a real mode-0600 file")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return serviceSecrets{}, err
		}
		decoder := json.NewDecoder(strings.NewReader(string(data)))
		decoder.DisallowUnknownFields()
		var secrets serviceSecrets
		if err := decoder.Decode(&secrets); err != nil {
			return serviceSecrets{}, fmt.Errorf("parse service secrets: %w", err)
		}
		if _, _, err := secrets.keys(); err != nil {
			return serviceSecrets{}, err
		}
		return secrets, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return serviceSecrets{}, err
	}

	first, err := generate()
	if err != nil {
		return serviceSecrets{}, fmt.Errorf("generate Gateway service key: %w", err)
	}
	second, err := generate()
	if err != nil {
		return serviceSecrets{}, fmt.Errorf("generate Vendor service key: %w", err)
	}
	if crypto.PubkeyToAddress(first.PublicKey) == crypto.PubkeyToAddress(second.PublicKey) {
		return serviceSecrets{}, errors.New("generated Gateway and Vendor service identities match")
	}
	secrets := serviceSecrets{
		SchemaVersion:     serviceSecretsVersion,
		GatewayPrivateKey: "0x" + common.Bytes2Hex(crypto.FromECDSA(first)),
		VendorPrivateKey:  "0x" + common.Bytes2Hex(crypto.FromECDSA(second)),
	}
	data, err := json.MarshalIndent(secrets, "", "  ")
	if err != nil {
		return serviceSecrets{}, err
	}
	temp, err := os.CreateTemp(dir, ".service-secrets-*.tmp")
	if err != nil {
		return serviceSecrets{}, err
	}
	tempPath := temp.Name()
	cleanup := func() { _ = temp.Close(); _ = os.Remove(tempPath) }
	if err := temp.Chmod(0o600); err != nil {
		cleanup()
		return serviceSecrets{}, err
	}
	if _, err := temp.Write(data); err != nil {
		cleanup()
		return serviceSecrets{}, err
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		return serviceSecrets{}, err
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempPath)
		return serviceSecrets{}, err
	}
	if err := os.Rename(tempPath, path); err != nil {
		_ = os.Remove(tempPath)
		return serviceSecrets{}, err
	}
	dirHandle, err := os.Open(dir)
	if err != nil {
		return serviceSecrets{}, err
	}
	err = dirHandle.Sync()
	_ = dirHandle.Close()
	if err != nil {
		return serviceSecrets{}, err
	}
	return secrets, nil
}

func (s serviceSecrets) keys() (*ecdsa.PrivateKey, *ecdsa.PrivateKey, error) {
	if s.SchemaVersion != serviceSecretsVersion {
		return nil, nil, fmt.Errorf("unsupported service-secret schema %d", s.SchemaVersion)
	}
	parse := func(label, value string) (*ecdsa.PrivateKey, error) {
		value = strings.TrimPrefix(strings.TrimPrefix(value, "0x"), "0X")
		if len(value) != 64 {
			return nil, fmt.Errorf("%s service key is malformed", label)
		}
		key, err := crypto.HexToECDSA(value)
		if err != nil {
			return nil, fmt.Errorf("%s service key is malformed: %w", label, err)
		}
		return key, nil
	}
	gateway, err := parse("Gateway", s.GatewayPrivateKey)
	if err != nil {
		return nil, nil, err
	}
	vendor, err := parse("Vendor", s.VendorPrivateKey)
	if err != nil {
		return nil, nil, err
	}
	if crypto.PubkeyToAddress(gateway.PublicKey) == crypto.PubkeyToAddress(vendor.PublicKey) {
		return nil, nil, errors.New("Gateway and Vendor service identities must differ")
	}
	return gateway, vendor, nil
}

func (s serviceSecrets) validate(owner common.Address) error {
	gateway, vendor, err := s.keys()
	if err != nil {
		return err
	}
	if owner != (common.Address{}) {
		if crypto.PubkeyToAddress(gateway.PublicKey) == owner || crypto.PubkeyToAddress(vendor.PublicKey) == owner {
			return errors.New("Owner, Gateway, and Vendor identities must be distinct")
		}
	}
	return nil
}

type nativeFunder interface {
	BalanceAt(context.Context, common.Address, *big.Int) (*big.Int, error)
	Transfer(context.Context, *ecdsa.PrivateKey, common.Address, *big.Int) (common.Hash, error)
}

func ensureServiceFunding(ctx context.Context, funder nativeFunder, ownerKey *ecdsa.PrivateKey, addresses []common.Address, target *big.Int) error {
	if ownerKey == nil || target == nil || target.Sign() <= 0 {
		return errors.New("Owner key and positive service funding target are required")
	}
	for _, address := range addresses {
		balance, err := funder.BalanceAt(ctx, address, nil)
		if err != nil {
			return fmt.Errorf("read service balance %s: %w", address.Hex(), err)
		}
		if balance == nil {
			return fmt.Errorf("read service balance %s: unavailable", address.Hex())
		}
		shortfall := new(big.Int).Sub(target, balance)
		if shortfall.Sign() <= 0 {
			continue
		}
		if _, err := funder.Transfer(ctx, ownerKey, address, shortfall); err != nil {
			return fmt.Errorf("fund service %s by %s wei: %w", address.Hex(), shortfall, err)
		}
	}
	return nil
}

type ethNativeFunder struct {
	client  *ethclient.Client
	chainID *big.Int
}

func (f *ethNativeFunder) BalanceAt(ctx context.Context, address common.Address, block *big.Int) (*big.Int, error) {
	return f.client.BalanceAt(ctx, address, block)
}

func (f *ethNativeFunder) Transfer(ctx context.Context, ownerKey *ecdsa.PrivateKey, to common.Address, amount *big.Int) (common.Hash, error) {
	from := crypto.PubkeyToAddress(ownerKey.PublicKey)
	nonce, err := f.client.PendingNonceAt(ctx, from)
	if err != nil {
		return common.Hash{}, err
	}
	gasPrice, err := f.client.SuggestGasPrice(ctx)
	if err != nil {
		return common.Hash{}, err
	}
	tx := types.NewTransaction(nonce, to, amount, 21_000, gasPrice, nil)
	signed, err := types.SignTx(tx, types.LatestSignerForChainID(f.chainID), ownerKey)
	if err != nil {
		return common.Hash{}, err
	}
	if err := f.client.SendTransaction(ctx, signed); err != nil {
		return common.Hash{}, err
	}
	receipt, err := bind.WaitMined(ctx, f.client, signed)
	if err != nil {
		return signed.Hash(), err
	}
	if receipt.Status != types.ReceiptStatusSuccessful {
		return signed.Hash(), fmt.Errorf("service funding transaction reverted")
	}
	return signed.Hash(), nil
}

var forbiddenRepoPrivateKeys = map[string]struct{}{
	"DEPLOYMENT_PRIVATE_KEY": {},
	"AGENTVAULT_RELAY_KEY":   {},
	"AGENTVAULT_VENDOR_KEY":  {},
	"PROXY_PRIVATE_KEY":      {},
	"PRIVATE_KEY":            {},
}

func rejectRepoPrivateKeys(repoRoot string) error {
	for _, relative := range []string{".env", filepath.Join("config", "coston2", "x402-demo.env")} {
		path := filepath.Join(repoRoot, relative)
		file, err := os.Open(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("inspect %s: %w", relative, err)
		}
		scanner := bufio.NewScanner(file)
		lineNumber := 0
		for scanner.Scan() {
			lineNumber++
			line := strings.TrimSpace(scanner.Text())
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
			if line == "" || strings.HasPrefix(line, "#") || !strings.Contains(line, "=") {
				continue
			}
			parts := strings.SplitN(line, "=", 2)
			name := strings.TrimSpace(parts[0])
			if _, forbidden := forbiddenRepoPrivateKeys[name]; !forbidden {
				continue
			}
			if relative == ".env" && name == "DEPLOYMENT_PRIVATE_KEY" {
				continue
			}
			value := strings.TrimSpace(parts[1])
			value = strings.Trim(value, "\"'")
			if value != "" {
				_ = file.Close()
				return fmt.Errorf("%s:%d contains forbidden non-empty %s; remove private keys from repository env files", relative, lineNumber, name)
			}
		}
		scanErr := scanner.Err()
		_ = file.Close()
		if scanErr != nil {
			return fmt.Errorf("inspect %s: %w", relative, scanErr)
		}
	}
	return nil
}
