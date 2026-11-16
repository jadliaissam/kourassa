package notify

// SetEachChunk lowers Each's chunk size for a test; the returned func
// restores it.
func SetEachChunk(n int) func() {
	old := eachChunk
	eachChunk = n
	return func() { eachChunk = old }
}
