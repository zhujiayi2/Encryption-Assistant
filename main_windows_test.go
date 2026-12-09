package main

import (
	"syscall"
	"testing"
)

// The icon comes from rsrc_windows_*.syso, made by scripts/make-icons.py.
func TestWindowsIconResource(t *testing.T) {
	user := syscall.NewLazyDLL("user32.dll")
	instance, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	for _, size := range []uintptr{16, 32, 48, 256} {
		icon, _, err := user.NewProc("LoadImageW").Call(instance, 1, 1, size, size, 0)
		if icon == 0 {
			t.Errorf("the program has no %dpx icon: %v", size, err)
		}
	}
}
