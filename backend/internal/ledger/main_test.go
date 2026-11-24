package ledger_test

import (
	"os"
	"testing"

	"github.com/Rombond/budgestify/backend/internal/ledger"
)

// The review fixtures are small: every Merchant is listed, whatever its number of lines, unless a test sets the
// threshold itself (TestReviewListsOnlyRecurringMerchants).
func TestMain(m *testing.M) {
	ledger.MinReviewLines = 1
	os.Exit(m.Run())
}
