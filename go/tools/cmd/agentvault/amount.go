package main

import (
	"fmt"
	"math/big"
	"strings"
)

const usdt0Decimals = 6

var usdt0Scale = big.NewInt(1_000_000)

// parseUSDT0Amount parses either the CLI's default human-USDT0 form or the
// explicitly requested legacy atomic-unit form. It intentionally rejects the
// old README's bare "1000000" spelling in human mode instead of silently
// turning a former 1.00-USDT0 deposit into a 1,000,000-USDT0 deposit.
func parseUSDT0Amount(input string, atomic bool) (*big.Int, error) {
	if input == "" || strings.Trim(input, "0123456789.") != "" {
		return nil, fmt.Errorf("amount must be a plain decimal (no sign or exponent)")
	}
	if atomic {
		if strings.Contains(input, ".") {
			return nil, fmt.Errorf("--atomic amount must be a positive integer of atomic USDT0 units")
		}
		amount, ok := new(big.Int).SetString(input, 10)
		if !ok || amount.Sign() <= 0 {
			return nil, fmt.Errorf("amount must be greater than zero")
		}
		return amount, nil
	}
	if input == "1000000" {
		return nil, fmt.Errorf("1000000 was the old atomic spelling for 1.00 USDT0; use 1.00, or pass --atomic 1000000 intentionally")
	}
	parts := strings.Split(input, ".")
	if len(parts) > 2 || parts[0] == "" || (len(parts) == 2 && parts[1] == "") {
		return nil, fmt.Errorf("amount must be a plain decimal such as 1.00")
	}
	fraction := ""
	if len(parts) == 2 {
		fraction = parts[1]
	}
	if len(fraction) > usdt0Decimals {
		return nil, fmt.Errorf("human USDT0 amount supports at most 6 decimal places")
	}
	whole, ok := new(big.Int).SetString(parts[0], 10)
	if !ok {
		return nil, fmt.Errorf("amount must be a plain decimal such as 1.00")
	}
	amount := new(big.Int).Mul(whole, usdt0Scale)
	if fraction != "" {
		fraction += strings.Repeat("0", usdt0Decimals-len(fraction))
		atomicFraction, _ := new(big.Int).SetString(fraction, 10)
		amount.Add(amount, atomicFraction)
	}
	if amount.Sign() <= 0 {
		return nil, fmt.Errorf("amount must be greater than zero")
	}
	return amount, nil
}

// formatUSDT0 renders six-decimal atomic units without losing precision,
// retaining at least two fractional digits for judge-readable money output.
func formatUSDT0(amount *big.Int) string {
	if amount == nil {
		return "unavailable"
	}
	sign := ""
	abs := new(big.Int).Set(amount)
	if abs.Sign() < 0 {
		sign = "-"
		abs.Abs(abs)
	}
	whole, fraction := new(big.Int), new(big.Int)
	whole.QuoRem(abs, usdt0Scale, fraction)
	frac := fmt.Sprintf("%06s", fraction.String())
	for len(frac) > 2 && strings.HasSuffix(frac, "0") {
		frac = strings.TrimSuffix(frac, "0")
	}
	return sign + whole.String() + "." + frac
}
