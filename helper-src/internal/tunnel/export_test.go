package tunnel

import (
	"strings"
	"testing"
)

func TestExportTextPreservesOversizedEndpoints(t *testing.T) {
	t.Parallel()

	for _, endpoint := range []Endpoint{
		{Name: strings.Repeat("n", 128), Address: "192.0.2.1:29450"},
		{Name: "node", Address: strings.Repeat("a", 63) + ".example.org:29450"},
	} {
		catalogs := map[Region]Catalog{
			RegionEU: {Pools: []Pool{{Name: "FRA", Tunnels: []Endpoint{endpoint}}}},
		}
		got := ExportText(catalogs)
		want := "\n" + endpoint.Name + ":" + endpoint.Address + "\n"
		if !strings.HasSuffix(got, want) {
			t.Errorf("export = %q, want final row %q", got, want)
		}
	}
}
