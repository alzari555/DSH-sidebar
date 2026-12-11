//go:build !windows

package native

import (
	"os"
	"path/filepath"
	"runtime"
)

// candidateDirs lists per-browser native messaging directories. The first
// entry (Mozilla) is always written; the others only when that browser's
// profile root already exists, so we never litter directories of browsers
// the user does not have.
func candidateDirs() (always string, optional []string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", nil
	}
	if runtime.GOOS == "darwin" {
		base := filepath.Join(home, "Library", "Application Support")
		return filepath.Join(base, "Mozilla", "NativeMessagingHosts"), []string{
			filepath.Join(base, "zen", "NativeMessagingHosts"),
			filepath.Join(base, "LibreWolf", "NativeMessagingHosts"),
			filepath.Join(base, "Waterfox", "NativeMessagingHosts"),
		}
	}
	return filepath.Join(home, ".mozilla", "native-messaging-hosts"), []string{
		filepath.Join(home, ".zen", "native-messaging-hosts"),
		filepath.Join(home, ".librewolf", "native-messaging-hosts"),
		filepath.Join(home, ".waterfox", "native-messaging-hosts"),
	}
}

func registerPlatform(_ string, data []byte) ([]string, error) {
	always, optional := candidateDirs()
	if always == "" {
		return nil, os.ErrNotExist
	}
	dirs := []string{always}
	for _, d := range optional {
		if _, err := os.Stat(filepath.Dir(d)); err == nil {
			dirs = append(dirs, d)
		}
	}
	var written []string
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return written, err
		}
		target := filepath.Join(d, HostName+".json")
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return written, err
		}
		written = append(written, target)
	}
	return written, nil
}

func unregisterPlatform() error {
	always, optional := candidateDirs()
	for _, d := range append([]string{always}, optional...) {
		if d != "" {
			_ = os.Remove(filepath.Join(d, HostName+".json"))
		}
	}
	return nil
}
