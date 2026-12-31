package main

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	advapi32            = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW   = advapi32.NewProc("RegOpenKeyExW")
	procRegSetValueExW  = advapi32.NewProc("RegSetValueExW")
	procRegDeleteValueW = advapi32.NewProc("RegDeleteValueW")
	procRegQueryValueEx = advapi32.NewProc("RegQueryValueExW")
	procRegCloseKey     = advapi32.NewProc("RegCloseKey")
)

const (
	hkeyCurrentUser = uintptr(0x80000001)
	keyRead         = 0x20019
	keySetValue     = 0x0002
	regSZ           = 1
	runKeyPath      = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValueName    = "PCRemote"
)

func IsAutoStartEnabled() bool {
	pathPtr, _ := syscall.UTF16PtrFromString(runKeyPath)
	var hKey uintptr
	r, _, _ := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(pathPtr)), 0, keyRead, uintptr(unsafe.Pointer(&hKey)))
	if r != 0 {
		return false
	}
	defer func() { _, _, _ = procRegCloseKey.Call(hKey) }()
	namePtr, _ := syscall.UTF16PtrFromString(runValueName)
	var dataType uint32
	var dataLen uint32
	r, _, _ = procRegQueryValueEx.Call(hKey, uintptr(unsafe.Pointer(namePtr)), 0, uintptr(unsafe.Pointer(&dataType)), 0, uintptr(unsafe.Pointer(&dataLen)))
	return r == 0 && dataLen > 0
}

func SetAutoStart(enable bool) error {
	pathPtr, _ := syscall.UTF16PtrFromString(runKeyPath)
	var hKey uintptr
	r, _, _ := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(pathPtr)), 0, keySetValue, uintptr(unsafe.Pointer(&hKey)))
	if r != 0 {
		return syscall.Errno(r)
	}
	defer func() { _, _, _ = procRegCloseKey.Call(hKey) }()
	namePtr, _ := syscall.UTF16PtrFromString(runValueName)
	if !enable {
		r, _, _ = procRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(namePtr)))
		if r == 0 || r == 2 {
			return nil
		}
		return syscall.Errno(r)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	val := `"` + exe + `" --open-ui=false`
	u16, err := syscall.UTF16FromString(val)
	if err != nil {
		return err
	}
	r, _, _ = procRegSetValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(namePtr)),
		0,
		regSZ,
		uintptr(unsafe.Pointer(&u16[0])),
		uintptr(len(u16)*2),
	)
	if r != 0 {
		return syscall.Errno(r)
	}
	return nil
}
