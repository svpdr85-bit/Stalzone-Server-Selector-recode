// Package launch builds the native launcher arguments from the saved selection.
package launch

import (
	"context"
	"strings"
	"time"

	"github.com/SilentBless/stalzone-tunnel-switcher/internal/tunnel"
)

const overridePrefix = "-Droxy_address_override."

// Args applies manual choices and, when enabled, a fresh choice for the launch region.
func Args(ctx context.Context, original []string, settings tunnel.Settings) []string {
	var best tunnel.Selection
	var found bool
	if settings.AutoRegion.Valid() && settings.Validate() == nil {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		best, found = tunnel.BestAtLaunch(ctx, settings)
	}
	var overrides []string
	for _, region := range tunnel.Regions() {
		selection, ok := settings.Override(region)
		if region == settings.AutoRegion {
			selection, ok = best, found
		}
		if !ok || selection.Region != region {
			continue
		}
		if err := selection.Validate(); err != nil {
			continue
		}
		overrides = append(overrides, overridePrefix+string(region)+"="+selection.Address)
	}
	if len(overrides) == 0 {
		return original
	}
	args := make([]string, 0, len(original)+len(overrides))
replace:
	for _, arg := range original {
		key, _, hasValue := strings.Cut(arg, "=")
		if hasValue && strings.HasPrefix(key, overridePrefix) {
			for _, override := range overrides {
				overrideKey, _, _ := strings.Cut(override, "=")
				if key == overrideKey {
					continue replace
				}
			}
		}
		args = append(args, arg)
	}
	return append(args, overrides...)
}
