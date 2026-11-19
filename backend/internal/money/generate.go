package money

// The web app's copy of the digits table (frontend/src/lib/api/currency-digits.json); CI fails on drift.
//go:generate go run ../../cmd/gen-currency-digits ../../../frontend/src/lib/api/currency-digits.json
