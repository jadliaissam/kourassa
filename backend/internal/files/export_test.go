package files

// TestStore is testStore for the external test package (files_test), which
// needs the orgs routes and so cannot be an internal test (import cycle).
var TestStore = testStore
