package tunnel

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
)

const (
	exportName     = "tunnels.txt"
	exportWidth    = 72
	exportRegionW  = 6
	maxExportBytes = 4 << 20
)

// ExportText renders fetched catalogs as a fixed-width, column-aligned list.
func ExportText(catalogs map[Region]Catalog) string {
	nameW, portW := 0, 0
	for _, catalog := range catalogs {
		for _, pool := range catalog.Pools {
			for _, endpoint := range pool.Tunnels {
				nameW = max(nameW, len(endpoint.Name))
				if _, port, err := net.SplitHostPort(endpoint.Address); err == nil {
					portW = max(portW, len(port))
				}
			}
		}
	}

	var b strings.Builder
	for _, region := range Regions() {
		catalog, ok := catalogs[region]
		if !ok || len(catalog.Pools) == 0 {
			continue
		}

		b.WriteString(regionHeader(region.Label()))
		for _, pool := range catalog.Pools {
			fmt.Fprintf(&b, "-------------%s:\n", pool.Name)
			for _, endpoint := range pool.Tunnels {
				host, port, err := net.SplitHostPort(endpoint.Address)
				if err != nil {
					fmt.Fprintf(&b, "%s: %s\n", endpoint.Name, endpoint.Address)
					continue
				}
				prefix := fmt.Sprintf("%-*s:", nameW, endpoint.Name)
				suffix := fmt.Sprintf(":%*s", portW, port)
				hostField := max(0, exportWidth-len(prefix)-len(suffix))
				start := regionLeft() - 1 - len(prefix)
				fmt.Fprintf(&b, "%s%s%s\n", prefix, leftAt(host, hostField, start), suffix)
			}
		}
	}
	return b.String()
}

func regionHeader(label string) string {
	label = center(label, exportRegionW)
	left := regionLeft()
	return strings.Repeat("=", left) + label + strings.Repeat("=", exportWidth-len(label)-left) + "\n"
}

// regionLeft is the column where the region label starts.
func regionLeft() int {
	return (exportWidth - exportRegionW + 1) / 2
}

// center pads s with spaces on both sides to reach width.
func center(s string, width int) string {
	if len(s) >= width {
		return s
	}
	pad := width - len(s)
	left := (pad + 1) / 2
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", pad-left)
}

// leftAt pads s to width with s starting at column start.
func leftAt(s string, width, start int) string {
	if len(s) >= width {
		return s
	}
	start = max(0, min(start, width-len(s)))
	return strings.Repeat(" ", start) + s + strings.Repeat(" ", width-start-len(s))
}

// SaveExport writes all fetched catalogs to tunnels.txt and returns its path.
func SaveExport(catalogs map[Region]Catalog) (string, error) {
	path, err := dataPath(exportName)
	if err != nil {
		return "", err
	}
	data := []byte(ExportText(catalogs))
	if err := writeFile(path, data, maxExportBytes); err != nil {
		return "", fmt.Errorf("save %s: %w", exportName, err)
	}
	return path, nil
}

// FetchAll returns a catalog per region, reusing cached entries and fetching
// the rest from the API. Regions that fail are omitted.
func FetchAll(ctx context.Context, cached map[Region]Catalog) map[Region]Catalog {
	results := make([]Catalog, len(regions))
	var wg sync.WaitGroup
	for i, region := range regions {
		if catalog := cached[region]; len(catalog.Pools) > 0 {
			results[i] = catalog
			continue
		}
		wg.Go(func() {
			if catalog, err := Fetch(ctx, region); err == nil {
				results[i] = catalog
			}
		})
	}
	wg.Wait()

	catalogs := make(map[Region]Catalog, len(regions))
	for i, catalog := range results {
		if len(catalog.Pools) > 0 {
			catalogs[regions[i]] = catalog
		}
	}
	return catalogs
}
