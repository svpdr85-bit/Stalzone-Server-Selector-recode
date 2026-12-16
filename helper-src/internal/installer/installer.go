// Package installer owns the switcher's single IFEO registration.
package installer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	Target        = "start_protected_game.exe"
	ifeoPath      = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Image File Execution Options\` + Target
	serviceName   = "service.exe"
	debuggerValue = "Debugger"
	registryView  = registry.WOW64_64KEY
)

type Entry struct {
	Target    string
	Installed bool
	Owned     bool
	Err       error
}

// ExpectedServicePath is the helper supplied beside the menu executable.
func ExpectedServicePath() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(self), serviceName), nil
}

func LocalServiceExists() (string, bool, error) {
	path, err := ExpectedServicePath()
	if err != nil {
		return "", false, err
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, false, nil
	}
	if err != nil {
		return path, false, err
	}
	if !info.Mode().IsRegular() {
		return path, false, fmt.Errorf("%s is not a regular file", serviceName)
	}
	return path, true, nil
}

func installedServicePath() (string, error) {
	root, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return "", fmt.Errorf("find Program Files: %w", err)
	}
	return filepath.Join(root, "Stalzone Tunnel Switcher", serviceName), nil
}

func Install() error {
	source, exists, err := LocalServiceExists()
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("%s must be next to cli.exe", serviceName)
	}
	destination, err := installedServicePath()
	if err != nil {
		return err
	}
	key, _, err := registry.CreateKey(registry.LOCAL_MACHINE, ifeoPath, registry.QUERY_VALUE|registry.SET_VALUE|registryView)
	if err != nil {
		return fmt.Errorf("open IFEO registration for installation: %w", err)
	}
	defer key.Close()

	entry := readEntry(key, destination)
	if entry.Err != nil {
		return entry.Err
	}
	if entry.Installed && !entry.Owned {
		return fmt.Errorf("%s already has a different Debugger", Target)
	}
	if err := installService(source, destination); err != nil {
		return fmt.Errorf("install launch helper: %w", err)
	}
	if !entry.Owned {
		if err := key.SetStringValue(debuggerValue, command(destination)); err != nil {
			return fmt.Errorf("register launch helper: %w", err)
		}
	}
	return nil
}

func Uninstall() error {
	path, err := installedServicePath()
	if err != nil {
		return err
	}
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, ifeoPath, registry.QUERY_VALUE|registry.SET_VALUE|registryView)
	if err == nil {
		defer key.Close()
		entry := readEntry(key, path)
		if entry.Err != nil {
			return entry.Err
		}
		if entry.Installed && !entry.Owned {
			return fmt.Errorf("%s has a different Debugger, left unchanged", Target)
		}
		if entry.Owned {
			if err := key.DeleteValue(debuggerValue); err != nil {
				return fmt.Errorf("remove IFEO registration: %w", err)
			}
		}
	} else if !errors.Is(err, registry.ErrNotExist) {
		return fmt.Errorf("open IFEO registration for removal: %w", err)
	}
	if err := removeService(path); err != nil {
		return fmt.Errorf("remove launch helper: %w", err)
	}
	return nil
}

func Status() []Entry {
	path, err := installedServicePath()
	if err != nil {
		return []Entry{{Target: Target, Err: err}}
	}
	return []Entry{registeredEntry(path)}
}

func registeredEntry(path string) Entry {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, ifeoPath, registry.QUERY_VALUE|registryView)
	if err == nil {
		defer key.Close()
		return readEntry(key, path)
	}
	entry := Entry{Target: Target}
	if !errors.Is(err, registry.ErrNotExist) {
		entry.Err = fmt.Errorf("read IFEO registration: %w", err)
	}
	return entry
}

// CheckInvocation limits native re-launch to the executable and registry entry we own.
func CheckInvocation(target string) error {
	if !filepath.IsAbs(target) || !strings.EqualFold(filepath.Base(target), Target) {
		return fmt.Errorf("expected an absolute path to %s", Target)
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	path, err := installedServicePath()
	if err != nil {
		return err
	}
	if !strings.EqualFold(self, path) {
		return errors.New("launch helper is not running from its installed location")
	}
	entry := registeredEntry(path)
	if entry.Err != nil {
		return entry.Err
	}
	if !entry.Owned {
		return errors.New("launch helper does not own the IFEO registration")
	}
	return nil
}

func readEntry(key registry.Key, path string) Entry {
	entry := Entry{Target: Target}
	filter, _, err := key.GetIntegerValue("UseFilter")
	if (err == nil && filter != 0) || (err != nil && !errors.Is(err, registry.ErrNotExist)) {
		entry.Err = fmt.Errorf("%s has a custom IFEO filter, left unchanged", Target)
		return entry
	}
	value, kind, err := key.GetStringValue(debuggerValue)
	if err == nil {
		entry.Installed = true
		entry.Owned = kind == registry.SZ && strings.EqualFold(value, command(path))
	} else if !errors.Is(err, registry.ErrNotExist) {
		entry.Err = fmt.Errorf("read IFEO Debugger: %w", err)
	}
	return entry
}

func command(path string) string { return `"` + path + `"` }
