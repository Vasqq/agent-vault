package main

import (
	"crypto/ecdsa"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/joho/godotenv"
)

// loadOwnerPrivateKey reads only the checkout's private .env. It deliberately
// ignores the process environment so an exported key cannot silently override
// the file the Owner reviewed.
func loadOwnerPrivateKey(repoRoot string) (*ecdsa.PrivateKey, error) {
	path := filepath.Join(repoRoot, ".env")
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf(".env is missing; run ./scripts/use-chain.sh coston2 go")
		}
		return nil, fmt.Errorf("inspect .env: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, fmt.Errorf(".env must be a regular non-symlink file")
	}
	if info.Mode().Perm() != 0o600 {
		return nil, fmt.Errorf(".env permissions are %04o; run chmod 600 .env", info.Mode().Perm())
	}

	values, err := godotenv.Read(path)
	if err != nil {
		return nil, fmt.Errorf("read .env: %w", err)
	}
	rawValue, ok := values["DEPLOYMENT_PRIVATE_KEY"]
	if !ok || rawValue == "" {
		return nil, fmt.Errorf("DEPLOYMENT_PRIVATE_KEY is empty in .env")
	}
	raw := []byte(rawValue)
	keyBytes, err := decodePrivateKeyBytes(raw)
	for i := range raw {
		raw[i] = 0
	}
	if err != nil {
		return nil, fmt.Errorf("DEPLOYMENT_PRIVATE_KEY must be a 64-hex-character private key in .env: %w", err)
	}
	key, err := crypto.ToECDSA(keyBytes)
	for i := range keyBytes {
		keyBytes[i] = 0
	}
	if err != nil {
		return nil, fmt.Errorf("parse DEPLOYMENT_PRIVATE_KEY from .env: %w", err)
	}
	return key, nil
}

func loadOwnerPrivateKeyFromWorkingDirectory() (*ecdsa.PrivateKey, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("determine working directory: %w", err)
	}
	repoRoot, err := findRepoRoot(cwd)
	if err != nil {
		return nil, err
	}
	return loadOwnerPrivateKey(repoRoot)
}
