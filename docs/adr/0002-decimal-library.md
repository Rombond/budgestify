# 0002 — shopspring/decimal for exact decimals

**Status:** accepted (2026-11-18)

## Context
ADR 0001 keeps amounts as int64 minor units, but exchange rates (and later security quantities and prices) are
decimals, and `money.Convert` must multiply exactly and round once, half to even.

## Decision
Use `github.com/shopspring/decimal` inside `internal/money` only.

## Alternatives
- `cockroachdb/apd`: arbitrary precision with explicit contexts and GDA-conformant rounding. More correct in
  theory, but every operation needs a `Context` and error plumbing; our needs (one multiply, a shift, one
  rounding) do not use its strengths.
- `math/big.Rat`: exact, no dependency, but no decimal parsing/formatting or rounding modes; we would rebuild them.

## Consequences
shopspring multiplies exactly (big.Int coefficient, no precision loss); only division is rounded (16 digits by
default), and `money` never divides decimals: `Split` uses big.Int integer arithmetic. `RoundBank` gives half to
even. The type is used only behind the money module's interface, so it can be swapped.
