//go:build !windows

package native

import "os"

// ensureExecutable makes the native host binary runnable. Firefox refuses to
// start a stdio native host whose executable bit is missing, which happens
// when the binary is unzipped from an archive on macOS and Linux.
func ensureExecutable(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Mode().Perm()&0o111 != 0 {
		return nil
	}
	return os.Chmod(path, info.Mode().Perm()|0o755)
}
