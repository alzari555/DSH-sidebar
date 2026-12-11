//go:build windows

package native

// ensureExecutable is a no-op on Windows, where the executable bit does not
// exist and the .exe extension is what makes a binary launchable.
func ensureExecutable(string) error { return nil }
