// Package process re-launches the protected game launcher without recursing
// into the switcher's own IFEO entry.
package process

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"unsafe"

	"github.com/SilentBless/stalzone-tunnel-switcher/internal/winapi"
	"golang.org/x/sys/windows"
)

var (
	procRtlCreateProcessParametersEx = winapi.Ntdll.NewProc("RtlCreateProcessParametersEx")
	procNtCreateUserProcess          = winapi.Ntdll.NewProc("NtCreateUserProcess")
	procRtlDestroyProcessParameters  = winapi.Ntdll.NewProc("RtlDestroyProcessParameters")
)

const (
	psAttrImageName                  = 0x00020005
	rtlUserProcParamsNormalized      = 0x01
	ifeoSkipDebugger                 = 0x04
	processCreateFlagsInheritHandles = 0x04
	processQueryAndSync              = windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.SYNCHRONIZE
	threadQueryLimitedInformation    = windows.THREAD_QUERY_LIMITED_INFORMATION
)

type unicodeString struct {
	Length        uint16
	MaximumLength uint16
	_             [4]byte
	Buffer        *uint16
}

type psAttribute struct {
	Attribute    uintptr
	Size         uintptr
	Value        uintptr
	ReturnLength uintptr
}

type psImageAttribute struct {
	TotalLength uintptr
	Image       psAttribute
}

// PS_CREATE_INFO for the 64-bit ABI, with only the initial state exposed.
type psCreateInfo struct {
	Size      uintptr
	State     uint32
	_         uint32
	InitFlags uint32
	_         [0x44]byte
}

func newUnicodeString(s string) (unicodeString, []uint16, error) {
	buf, err := windows.UTF16FromString(s)
	if err != nil {
		return unicodeString{}, nil, fmt.Errorf("encode launcher parameters: %w", err)
	}
	if len(buf) > 0x7fff {
		return unicodeString{}, nil, fmt.Errorf("launcher parameters exceed the Windows size limit")
	}
	return unicodeString{
		Length:        uint16((len(buf) - 1) * 2),
		MaximumLength: uint16(len(buf) * 2),
		Buffer:        &buf[0],
	}, buf, nil
}

func envBlock() []uint16 {
	var block []uint16
	for _, e := range os.Environ() {
		s, err := windows.UTF16FromString(e)
		if err != nil {
			continue
		}
		block = append(block, s...)
	}
	if len(block) == 0 {
		return []uint16{0, 0}
	}
	return append(block, 0)
}

// Run starts the original launcher and returns its exit code.
func Run(args []string) (int, error) {
	exePath := args[0]
	ntPath := `\??\` + exePath
	switch {
	case strings.HasPrefix(exePath, `\\?\`):
		ntPath = `\??\` + exePath[4:]
	case strings.HasPrefix(exePath, `\\`):
		ntPath = `\??\UNC\` + exePath[2:]
	}
	cmdLine := windows.ComposeCommandLine(args)
	workDir, err := os.Getwd()
	if err != nil {
		return 1, fmt.Errorf("find launcher working directory: %w", err)
	}
	imgUS, imgBuf, err := newUnicodeString(exePath)
	if err != nil {
		return 1, err
	}
	cmdUS, cmdBuf, err := newUnicodeString(cmdLine)
	if err != nil {
		return 1, err
	}
	wdUS, wdBuf, err := newUnicodeString(workDir)
	if err != nil {
		return 1, err
	}
	ntUS, ntBuf, err := newUnicodeString(ntPath)
	if err != nil {
		return 1, err
	}
	desktopUS, desktopBuf, err := newUnicodeString(`WinSta0\Default`)
	if err != nil {
		return 1, err
	}
	env := envBlock()

	var params uintptr
	status, _, _ := procRtlCreateProcessParametersEx.Call(
		uintptr(unsafe.Pointer(&params)),
		uintptr(unsafe.Pointer(&imgUS)),
		0,
		uintptr(unsafe.Pointer(&wdUS)),
		uintptr(unsafe.Pointer(&cmdUS)),
		uintptr(unsafe.Pointer(&env[0])),
		0,
		uintptr(unsafe.Pointer(&desktopUS)),
		0, 0,
		rtlUserProcParamsNormalized,
	)
	if status != 0 {
		return 1, fmt.Errorf("RtlCreateProcessParametersEx: NTSTATUS 0x%08x", status)
	}
	defer procRtlDestroyProcessParameters.Call(params)

	ci := psCreateInfo{Size: unsafe.Sizeof(psCreateInfo{}), InitFlags: ifeoSkipDebugger}

	al := psImageAttribute{
		TotalLength: unsafe.Sizeof(psImageAttribute{}),
		Image: psAttribute{
			Attribute: psAttrImageName,
			Size:      uintptr(ntUS.Length),
			Value:     uintptr(unsafe.Pointer(ntUS.Buffer)),
		},
	}

	var hProcess, hThread windows.Handle
	status, _, _ = procNtCreateUserProcess.Call(
		uintptr(unsafe.Pointer(&hProcess)),
		uintptr(unsafe.Pointer(&hThread)),
		processQueryAndSync, threadQueryLimitedInformation,
		0, 0,
		processCreateFlagsInheritHandles,
		0,
		params,
		uintptr(unsafe.Pointer(&ci)),
		uintptr(unsafe.Pointer(&al)),
	)

	// Keep the UTF-16 buffers alive across the syscall — NtCreateUserProcess
	// reads the fields referenced by params/attribute list.
	runtime.KeepAlive(imgBuf)
	runtime.KeepAlive(cmdBuf)
	runtime.KeepAlive(wdBuf)
	runtime.KeepAlive(ntBuf)
	runtime.KeepAlive(env)
	runtime.KeepAlive(desktopBuf)

	if status != 0 {
		return 1, fmt.Errorf("NtCreateUserProcess: NTSTATUS 0x%08x", status)
	}
	defer windows.CloseHandle(hProcess)
	_ = windows.CloseHandle(hThread)

	if _, err := windows.WaitForSingleObject(hProcess, windows.INFINITE); err != nil {
		return 1, fmt.Errorf("wait for game launcher: %w", err)
	}
	var code uint32
	if err := windows.GetExitCodeProcess(hProcess, &code); err != nil {
		return 1, fmt.Errorf("read game launcher exit code: %w", err)
	}
	return int(code), nil
}
