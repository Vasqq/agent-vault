package main

import (
	"encoding/json"
	"math/big"
	"strings"
	"testing"
)

func TestParseUSDT0Amount(t *testing.T) {
	tests := []struct {
		name, input string
		atomic      bool
		want        string
		wantErr     string
	}{
		{name: "whole human unit", input: "1", want: "1000000"},
		{name: "two decimal human units", input: "1.00", want: "1000000"},
		{name: "six decimals", input: "0.000001", want: "1"},
		{name: "legacy atomic explicit", input: "1000000", atomic: true, want: "1000000"},
		{name: "old README spelling is not silently reinterpreted", input: "1000000", wantErr: "--atomic"},
		{name: "zero", input: "0", wantErr: "greater than zero"},
		{name: "negative", input: "-1", wantErr: "plain decimal"},
		{name: "positive sign", input: "+1", wantErr: "plain decimal"},
		{name: "exponent", input: "1e6", wantErr: "plain decimal"},
		{name: "too precise", input: "0.0000001", wantErr: "at most 6"},
		{name: "atomic fraction", input: "1.0", atomic: true, wantErr: "atomic"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseUSDT0Amount(tc.input, tc.atomic)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("parseUSDT0Amount(%q, %t) error = %v, want containing %q", tc.input, tc.atomic, err, tc.wantErr)
				}
				return
			}
			if err != nil || got.String() != tc.want {
				t.Fatalf("parseUSDT0Amount(%q, %t) = %v, %v; want %s, nil", tc.input, tc.atomic, got, err, tc.want)
			}
		})
	}
}

func TestFormatUSDT0(t *testing.T) {
	for input, want := range map[string]string{
		"1":       "0.000001",
		"1000000": "1.00",
		"1500000": "1.50",
		"1234567": "1.234567",
	} {
		amount, _ := new(big.Int).SetString(input, 10)
		if got := formatUSDT0(amount); got != want {
			t.Errorf("formatUSDT0(%s) = %q, want %q", input, got, want)
		}
	}
}

func TestFundCommand_AtomicMigrationIsExplicit(t *testing.T) {
	cmd := newFundCmd()
	if cmd.Flags().Lookup("atomic") == nil {
		t.Fatal("fund command has no --atomic compatibility flag")
	}
	if !strings.Contains(cmd.Short+"\n"+cmd.Long, "human USDT0") || !strings.Contains(cmd.Short+"\n"+cmd.Long, "--atomic") {
		t.Fatalf("fund help does not explain human default and atomic migration:\n%s\n%s", cmd.Short, cmd.Long)
	}
	if err := cmd.ParseFlags([]string{"--atomic"}); err != nil {
		t.Fatal(err)
	}
	got, err := parseFundCommandAmount(cmd, []string{"1000000"})
	if err != nil || got.String() != "1000000" {
		t.Fatalf("explicit atomic Cobra path = %v, %v; want 1000000, nil", got, err)
	}
}

func TestFundResult_HumanAndJSONFields(t *testing.T) {
	r := fundResultFrom(big.NewInt(1_000_000), big.NewInt(500_000), big.NewInt(1_500_000))
	if r.AmountUSDT0 != "1.00" || r.AmountAtomic != "1000000" || r.BalanceAfterUSDT0 != "1.50" || r.BalanceAfterAtomic != "1500000" {
		t.Fatalf("fund result = %+v", r)
	}
	text := r.String()
	for _, want := range []string{"1.00 USDT0", "1000000 atomic", "1.50 USDT0", "1500000 atomic"} {
		if !strings.Contains(text, want) {
			t.Errorf("fund output missing %q: %s", want, text)
		}
	}
	encoded, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"amountUsdt0":"1.00"`, `"amountAtomic":"1000000"`, `"vaultBalanceAfterUsdt0":"1.50"`, `"vaultBalanceAfterAtomic":"1500000"`} {
		if !strings.Contains(string(encoded), want) {
			t.Errorf("fund JSON missing %s: %s", want, encoded)
		}
	}
}
