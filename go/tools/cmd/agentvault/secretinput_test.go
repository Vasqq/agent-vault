package main

import (
	"bytes"
	"testing"
)

func TestPromptPrivateKey_ParsesAndClearsRawInput(t *testing.T) {
	raw := []byte("  0x4c0883a69102937d6231471b5dbb6204fe512961708279e25a3b6ef2ef54f7a7\n")
	var out bytes.Buffer
	key, cleanup, err := promptPrivateKey(nil, &out, func(int) ([]byte, error) { return raw, nil })
	if err != nil {
		t.Fatal(err)
	}
	if key == nil || key.D == nil {
		t.Fatal("private key not parsed")
	}
	cleanup()
	for i, value := range raw {
		if value != 0 {
			t.Fatalf("raw input byte %d = %d, want cleared", i, value)
		}
	}
	if !bytes.Contains(out.Bytes(), []byte("Owner private key (hidden):")) {
		t.Fatalf("prompt output = %q", out.String())
	}
}

func TestPromptPrivateKey_RejectsMalformedAndClears(t *testing.T) {
	raw := []byte("not-a-key")
	_, cleanup, err := promptPrivateKey(nil, &bytes.Buffer{}, func(int) ([]byte, error) { return raw, nil })
	if err == nil {
		t.Fatal("malformed key accepted")
	}
	cleanup()
	for i, value := range raw {
		if value != 0 {
			t.Fatalf("raw input byte %d = %d, want cleared", i, value)
		}
	}
}
