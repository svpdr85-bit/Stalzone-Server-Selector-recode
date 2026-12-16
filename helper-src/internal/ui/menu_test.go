package ui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/SilentBless/stalzone-tunnel-switcher/internal/i18n"
	"github.com/SilentBless/stalzone-tunnel-switcher/internal/installer"
	"github.com/SilentBless/stalzone-tunnel-switcher/internal/tunnel"
)

func TestStatusDistinguishesLauncherDebuggerStates(t *testing.T) {
	catalog, err := i18n.LoadDir("../../langs")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name  string
		entry installer.Entry
		want  string
	}{
		{"missing", installer.Entry{}, "start_protected_game.exe: not installed"},
		{"owned", installer.Entry{Installed: true, Owned: true}, "start_protected_game.exe: installed"},
		{"foreign", installer.Entry{Installed: true}, "start_protected_game.exe: another debugger is registered"},
		{"unreadable", installer.Entry{Err: errors.New("access denied")}, "Could not check start_protected_game.exe: access denied"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entry := tt.entry
			entry.Target = "start_protected_game.exe"
			m := menuModel{
				screen:        screenStatus,
				catalog:       catalog,
				lang:          i18n.English,
				statusEntries: []installer.Entry{entry},
			}
			if got := ansi.Strip(m.View()); !strings.Contains(got, tt.want) {
				t.Fatalf("status does not contain %q:\n%s", tt.want, got)
			}
		})
	}
}

func TestLaunchRegionChangesOnlyAfterSave(t *testing.T) {
	setConfigDir := func(path string) {
		t.Setenv("APPDATA", path)
		t.Setenv("XDG_CONFIG_HOME", path)
		t.Setenv("HOME", path)
	}
	dir := t.TempDir()
	setConfigDir(dir)
	catalog, err := i18n.LoadDir("../../langs")
	if err != nil {
		t.Fatal(err)
	}
	m := menuModel{catalog: catalog, lang: i18n.English}
	choose := func(label string) {
		t.Helper()
		for _, item := range m.items() {
			if item.label == label && !item.disabled {
				item.run(&m)
				return
			}
		}
		t.Fatalf("menu option %q is missing or disabled", label)
	}
	choose("Tunnel at launch")
	choose("EU")
	m.goBack()
	choose("Tunnel at launch")
	if item := m.items()[m.selected]; !item.active || item.label != "EU" {
		t.Fatalf("reopening did not select the saved region: %q", item.label)
	}

	blocked := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(blocked, nil, 0600); err != nil {
		t.Fatal(err)
	}
	setConfigDir(blocked)
	choose("RU")
	if m.noticeKind != noticeError || !m.items()[m.selected].active {
		t.Fatal("failed save did not report the error and retain the active EU region")
	}

	setConfigDir(dir)
	choose("Off")
	settings, err := tunnel.LoadSettings()
	if err != nil || settings.AutoRegion != "" {
		t.Fatalf("disabling launch search did not persist: region=%q, err=%v", settings.AutoRegion, err)
	}
}
