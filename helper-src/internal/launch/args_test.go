package launch_test

import (
	"context"
	"slices"
	"testing"

	"github.com/SilentBless/stalzone-tunnel-switcher/internal/launch"
	"github.com/SilentBless/stalzone-tunnel-switcher/internal/tunnel"
)

func TestArgs(t *testing.T) {
	original := []string{
		`C:\Games\STALZONE\start_protected_game.exe`,
		`Game folder\`,
		"",
		"-Droxy_address_override.ru=192.0.2.1:29450",
		"-Droxy_address_override.eu=192.0.2.2:29450",
		"-Droxy_address_override.ru=192.0.2.3:29450",
	}
	tests := []struct {
		name       string
		selections []tunnel.Selection
		want       []string
	}{
		{"game default preserves arguments", nil, original},
		{
			"replaces only chosen realms and preserves ports",
			[]tunnel.Selection{
				{Region: tunnel.RegionRU, Address: "192.0.2.4:29450"},
				{Region: tunnel.RegionNA, Address: "[2001:db8::5]:29451"},
			},
			[]string{original[0], original[1], original[2], original[4],
				"-Droxy_address_override.ru=192.0.2.4:29450", "-Droxy_address_override.na=[2001:db8::5]:29451"},
		},
		{
			"invalid selection leaves launcher override intact",
			[]tunnel.Selection{{Region: tunnel.RegionRU, Address: "example.net:29450"}},
			original,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			settings := tunnel.DefaultSettings()
			for _, selection := range tt.selections {
				settings.SetOverride(selection)
			}
			if got := launch.Args(t.Context(), original, settings); !slices.Equal(got, tt.want) {
				t.Fatalf("Args() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCanceledLaunchSearchPreservesLauncherAndOtherRegions(t *testing.T) {
	settings := tunnel.DefaultSettings()
	settings.AutoRegion = tunnel.RegionRU
	settings.SetOverride(tunnel.Selection{Region: tunnel.RegionRU, Address: "192.0.2.10:29450"})
	settings.SetOverride(tunnel.Selection{Region: tunnel.RegionEU, Address: "192.0.2.20:29450"})
	original := []string{"game.exe", "-Droxy_address_override.ru=192.0.2.30:29450"}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got := launch.Args(ctx, original, settings)
	want := []string{original[0], original[1], "-Droxy_address_override.eu=192.0.2.20:29450"}
	if !slices.Equal(got, want) {
		t.Fatalf("Args() = %q, want %q", got, want)
	}
}
