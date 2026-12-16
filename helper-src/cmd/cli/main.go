package main

import (
	"fmt"
	"os"

	"github.com/SilentBless/stalzone-tunnel-switcher/internal/installer"
	"github.com/SilentBless/stalzone-tunnel-switcher/internal/ui"
	"golang.org/x/sys/windows"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if len(os.Args) == 2 && (os.Args[1] == "install" || os.Args[1] == "uninstall") {
			text, _ := windows.UTF16PtrFromString(err.Error())
			caption, _ := windows.UTF16PtrFromString("STALZONE Tunnel Switcher")
			_, _ = windows.MessageBox(0, text, caption, windows.MB_OK|windows.MB_ICONERROR)
		}
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return ui.Run()
	}
	if len(args) == 1 {
		switch args[0] {
		case "install":
			return installer.Install()
		case "uninstall":
			return installer.Uninstall()
		}
	}
	return fmt.Errorf("usage: cli.exe [install|uninstall]")
}
