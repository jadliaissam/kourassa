package courses

// SetOutlineHook sets the hook run before each row an outline writes
// (tests: a failure at row n), and returns a function that clears it.
func SetOutlineHook(h func(row int) error) func() {
	outlineHook = h
	return func() { outlineHook = nil }
}
