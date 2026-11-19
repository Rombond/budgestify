package ledger

// SetApplyPage changes ApplyRules' page size for a test and returns the restore function.
func SetApplyPage(n int) func() {
	old := applyPage
	applyPage = n
	return func() { applyPage = old }
}
