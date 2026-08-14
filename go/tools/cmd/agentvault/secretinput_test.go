package main

import (
	"bytes"
	"testing"
)

func TestPromptHiddenCredentialReturnsAndClearsRawInput(t *testing.T) {
	raw := []byte("credential-secret")
	var out bytes.Buffer
	got, cleanup, err := promptHidden(nil, &out, func(int) ([]byte, error) { return raw, nil }, "Agent Credential")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "credential-secret" {
		t.Fatalf("prompt value=%q", got)
	}
	cleanup()
	for i, value := range raw {
		if value != 0 {
			t.Fatalf("raw input byte %d = %d, want cleared", i, value)
		}
	}
	if !bytes.Contains(out.Bytes(), []byte("Agent Credential (hidden):")) {
		t.Fatalf("prompt output = %q", out.String())
	}
}

func TestPromptHiddenCredentialReadErrorClearsInput(t *testing.T) {
	raw := []byte("credential-secret")
	_, cleanup, err := promptHidden(nil, &bytes.Buffer{}, func(int) ([]byte, error) {
		return raw, bytes.ErrTooLarge
	}, "Agent Credential")
	if err == nil || !bytes.Contains([]byte(err.Error()), []byte("Agent Credential")) {
		t.Fatalf("read error=%v", err)
	}
	cleanup()
	for i, value := range raw {
		if value != 0 {
			t.Fatalf("raw input byte %d = %d, want cleared", i, value)
		}
	}
}
