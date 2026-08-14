package main

import (
	"encoding/hex"
	"fmt"
	"io"
	"os"
)

type hiddenReader func(fd int) ([]byte, error)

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
