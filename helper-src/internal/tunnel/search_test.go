package tunnel

import (
	"context"
	"encoding/binary"
	"net"
	"testing"
	"time"
)

// A negative RTT makes the prober reject the reply. A nil reply simulates loss.
func searchEndpoint(t *testing.T, name string, reply func(int) []byte) Endpoint {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		var token [probeRequestSize]byte
		for attempt := 1; ; attempt++ {
			n, peer, err := conn.ReadFromUDP(token[:])
			if err != nil {
				return
			}
			if response := reply(attempt); response != nil {
				copy(response, token[:n])
				if _, err := conn.WriteToUDP(response, peer); err != nil {
					return
				}
			}
		}
	}()
	t.Cleanup(func() {
		_ = conn.Close()
		<-done
	})
	endpoint := endpointForProbePort(t, conn.LocalAddr().(*net.UDPAddr).Port)
	endpoint.Name = name
	return endpoint
}

func searchReply(rtt int32, limited bool) []byte {
	response := make([]byte, probeResponseSize)
	binary.BigEndian.PutUint32(response[16:20], uint32(rtt))
	if limited {
		response[20] = 1
	}
	return response
}

func TestLaunchSearchPicksLowestEligibleServerRTT(t *testing.T) {
	t.Parallel()
	settings := DefaultSettings()
	settings.AutoRegion = RegionEU
	settings.TunnelSearch.Mode = SearchModeServerRTT
	settings.ToggleExcluded(RegionEU, "excluded")
	endpoint := func(name string, rtt int32, limited bool) Endpoint {
		return searchEndpoint(t, name, func(int) []byte { return searchReply(rtt, limited) })
	}
	winner := endpoint("winner", 10, false)
	hostname := endpoint("hostname", 1, false)
	_, port, err := net.SplitHostPort(hostname.Address)
	if err != nil {
		t.Fatal(err)
	}
	hostname.Address = net.JoinHostPort("localhost", port)
	catalog := Catalog{Pools: []Pool{
		{Name: "excluded", Tunnels: []Endpoint{endpoint("excluded", 1, false)}},
		{Name: "allowed", Tunnels: []Endpoint{
			endpoint("slower", 50, false), endpoint("full", 2, true), hostname, winner,
		}},
	}}
	got, ok := bestInCatalog(t.Context(), settings, catalog)
	want := Selection{Region: RegionEU, Pool: "allowed", Name: winner.Name, Address: winner.Address}
	if !ok || got != want {
		t.Fatalf("selection = %+v, %t, want %+v", got, ok, want)
	}
}

func TestLaunchSearchRequiresThreeNewRepliesEveryTime(t *testing.T) {
	t.Parallel()
	settings := DefaultSettings()
	settings.AutoRegion = RegionEU
	endpoint := searchEndpoint(t, "variable", func(n int) []byte {
		if n <= 3 || n == 6 || n == 7 {
			return searchReply(3, false)
		}
		return searchReply(-1, false)
	})
	catalog := Catalog{Pools: []Pool{{Name: "pool", Tunnels: []Endpoint{endpoint}}}}
	if got, ok := bestInCatalog(t.Context(), settings, catalog); !ok || got.Address != endpoint.Address {
		t.Fatalf("three replies: got %+v, %t", got, ok)
	}
	if got, ok := bestInCatalog(t.Context(), settings, catalog); ok {
		t.Fatalf("two new replies reused old measurements: %+v", got)
	}
}

func TestLaunchSearchKeepsFinishedSeriesWhenCanceled(t *testing.T) {
	t.Parallel()
	settings := DefaultSettings()
	settings.AutoRegion = RegionEU
	settings.TunnelSearch.Mode = SearchModeServerRTT
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	winner := searchEndpoint(t, "finished", func(int) []byte { return searchReply(900, false) })
	partial := searchEndpoint(t, "partial", func(n int) []byte {
		switch n {
		case 4:
			return nil
		case 5:
			cancel()
			return nil
		default:
			return searchReply(1, false)
		}
	})
	var endpoints []Endpoint
	for range ProbeConcurrency {
		endpoints = append(endpoints, searchEndpoint(t, "unreachable", func(int) []byte { return nil }))
	}
	endpoints = append(endpoints, partial, winner)
	catalog := Catalog{Pools: []Pool{{Name: "pool", Tunnels: endpoints}}}
	got, ok := bestInCatalog(ctx, settings, catalog)
	if ctx.Err() != context.Canceled {
		t.Fatalf("later endpoints did not get their probes before the deadline: %v", ctx.Err())
	}
	if !ok || got.Address != winner.Address {
		t.Fatalf("selection after cancellation = %+v, %t, want finished series", got, ok)
	}
}
