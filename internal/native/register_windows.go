//go:build windows

package native

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	advapi32            = syscall.NewLazyDLL("advapi32.dll")
	procRegCreateKeyExW = advapi32.NewProc("RegCreateKeyExW")
	procRegSetValueExW  = advapi32.NewProc("RegSetValueExW")
	procRegDeleteKeyW   = advapi32.NewProc("RegDeleteKeyW")
	procRegCloseKey     = advapi32.NewProc("RegCloseKey")
)

const (
	hkeyCurrentUser = uintptr(0x80000001)
	keyWrite        = 0x20006
	regSZ           = 1
)

func registrySubkey() string {
	return `Software\Mozilla\NativeMessagingHosts\` + HostName
}

// Firefox-family browsers (Firefox, Zen, LibreWolf, Waterfox) all read this HKCU key.
func registerPlatform(canonical string, _ []byte) ([]string, error) {
	if err := writeHKCUDefaultString(registrySubkey(), canonical); err != nil {
		return nil, err
	}
	return []string{`HKCU\` + registrySubkey() + ` -> ` + canonical}, nil
}

func unregisterPlatform() error {
	subkeyPtr, err := syscall.UTF16PtrFromString(registrySubkey())
	if err != nil {
		return err
	}
	ret, _, _ := procRegDeleteKeyW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(subkeyPtr)))
	if ret != 0 && ret != 2 {
		return fmt.Errorf("RegDeleteKeyW failed with code %d", ret)
	}
	return nil
}

func writeHKCUDefaultString(subkey string, value string) error {
	subkeyPtr, err := syscall.UTF16PtrFromString(subkey)
	if err != nil {
		return err
	}
	var hKey uintptr
	ret, _, _ := procRegCreateKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(subkeyPtr)),
		0, 0, 0,
		uintptr(keyWrite),
		0,
		uintptr(unsafe.Pointer(&hKey)),
		0,
	)
	if ret != 0 {
		return fmt.Errorf("RegCreateKeyExW failed with code %d", ret)
	}
	defer procRegCloseKey.Call(hKey)

	valUTF16, err := syscall.UTF16FromString(value)
	if err != nil {
		return err
	}
	ret, _, _ = procRegSetValueExW.Call(
		hKey,
		0, 0,
		uintptr(regSZ),
		uintptr(unsafe.Pointer(&valUTF16[0])),
		uintptr(len(valUTF16)*2),
	)
	if ret != 0 {
		return fmt.Errorf("RegSetValueExW failed with code %d", ret)
	}
	return nil
}
