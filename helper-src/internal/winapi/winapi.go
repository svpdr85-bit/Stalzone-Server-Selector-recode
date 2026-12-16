// Package winapi holds shared lazy-loaded Windows DLLs used by sibling packages.
package winapi

import "golang.org/x/sys/windows"

var (
	Kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	Ntdll    = windows.NewLazySystemDLL("ntdll.dll")
	Shell32  = windows.NewLazySystemDLL("shell32.dll")
)
