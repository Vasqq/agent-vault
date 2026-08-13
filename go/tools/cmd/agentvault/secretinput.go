package main

import (
	"crypto/ecdsa"
	"encoding/hex"
	"fmt"
	"io"
	"os"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

type hiddenReader func(fd int) ([]byte, error)

var ownerHiddenReader hiddenReader = term.ReadPassword
var ownerInput = os.Stdin

func promptHidden(in *os.File, out io.Writer, read hiddenReader, label string) ([]byte, func(), error) {
	fmt.Fprintf(out, "%s (hidden): ", label)
	fd := 0
	if in != nil {
		fd = int(in.Fd())
	}
	raw, err := read(fd)
	fmt.Fprintln(out)
	cleanup := func() {
		for i := range raw {
			raw[i] = 0
		}
	}
	if err != nil {
		cleanup()
		return nil, func() {}, fmt.Errorf("read %s: %w", label, err)
	}
	return raw, cleanup, nil
}

func promptPrivateKey(in *os.File, out io.Writer, read hiddenReader) (*ecdsa.PrivateKey, func(), error) {
	raw, cleanup, err := promptHidden(in, out, read, "Owner private key")
	if err != nil {
		return nil, func() {}, err
	}
	keyBytes, err := decodePrivateKeyBytes(raw)
	if err != nil {
		cleanup()
		return nil, func() {}, err
	}
	key, keyErr := crypto.ToECDSA(keyBytes)
	for i := range keyBytes {
		keyBytes[i] = 0
	}
	if keyErr != nil {
		cleanup()
		return nil, func() {}, fmt.Errorf("parse Owner key: %w", keyErr)
	}
	return key, cleanup, nil
}

func promptOwnerPrivateKey(cmd *cobra.Command) (*ecdsa.PrivateKey, error) {
	key, clearRaw, err := promptPrivateKey(ownerInput, cmd.OutOrStdout(), ownerHiddenReader)
	if err != nil {
		return nil, err
	}
	clearRaw()
	return key, nil
}

func decodePrivateKeyBytes(raw []byte) ([]byte, error) {
	start, end := 0, len(raw)
	for start < end && isASCIIWhitespace(raw[start]) {
		start++
	}
	for end > start && isASCIIWhitespace(raw[end-1]) {
		end--
	}
	trimmed := raw[start:end]
	if len(trimmed) >= 2 && trimmed[0] == '0' && (trimmed[1] == 'x' || trimmed[1] == 'X') {
		trimmed = trimmed[2:]
	}
	if len(trimmed) != 64 {
		return nil, fmt.Errorf("Owner private key must be exactly 32 bytes of hexadecimal")
	}
	decoded := make([]byte, 32)
	if _, err := hex.Decode(decoded, trimmed); err != nil {
		for i := range decoded {
			decoded[i] = 0
		}
		return nil, fmt.Errorf("Owner private key must be hexadecimal: %w", err)
	}
	return decoded, nil
}

func isASCIIWhitespace(value byte) bool {
	switch value {
	case ' ', '\t', '\n', '\r', '\v', '\f':
		return true
	default:
		return false
	}
}
