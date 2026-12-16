package main

import (
	"context"
	"fmt"
	"os"

	"github.com/SilentBless/stalzone-tunnel-switcher/internal/installer"
	"github.com/SilentBless/stalzone-tunnel-switcher/internal/launch"
	"github.com/SilentBless/stalzone-tunnel-switcher/internal/process"
	"github.com/SilentBless/stalzone-tunnel-switcher/internal/tunnel"
	"golang.org/x/sys/windows"
)

func main() {
	code, err := run(os.Args[1:])
	if err != nil {
		text, _ := windows.UTF16PtrFromString(err.Error())
		caption, _ := windows.UTF16PtrFromString("STALZONE Tunnel Switcher")
		_, _ = windows.MessageBox(0, text, caption, windows.MB_OK|windows.MB_ICONERROR)
		os.Exit(1)
	}
	os.Exit(code)
}

func run(args []string) (int, error) {
	if len(args) == 0 {
		return 1, fmt.Errorf("launch the game from its usual launcher")
	}
	if err := installer.CheckInvocation(args[0]); err != nil {
		return 1, err
	}
	settings, err := tunnel.LoadOverrides()
	if err == nil {
		args = launch.Args(context.Background(), args, settings)
	}
	return process.Run(args)
}
