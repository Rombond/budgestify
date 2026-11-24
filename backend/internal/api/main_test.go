package api_test

import (
	"os"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/ledger"
)

// Small fixtures: every Merchant is listed for review whatever its number of lines.
func TestMain(m *testing.M) {
	ledger.MinReviewLines = 1
	os.Exit(m.Run())
}
