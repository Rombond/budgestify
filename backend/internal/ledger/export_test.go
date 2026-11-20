package ledger

// SetApplyPage changes ApplyRules' page size for a test and returns the restore function.
func SetApplyPage(n int) func() {
	old := applyPage
	applyPage = n
	return func() { applyPage = old }
}

// SetApplyMaxPages changes the bound of full pages of a run for a test and returns the restore function.
func SetApplyMaxPages(n int) func() {
	old := applyMaxPages
	applyMaxPages = n
	return func() { applyMaxPages = old }
}
