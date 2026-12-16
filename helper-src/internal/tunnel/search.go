package tunnel

import (
	"context"
	"sync"
	"time"
)

const (
	SearchProbeCount = 5
	MinimumReplies   = 3
	ProbeInterval    = 100 * time.Millisecond
	ProbeConcurrency = 8
)

// ProbeSeries records completed probes, including failures. A context error
// indicates an incomplete series. If slots is non-nil, each probe uses one slot.
func ProbeSeries(ctx context.Context, target Target, count int, slots chan struct{}, record func(ProbeResult, error, time.Time)) error {
	return probeSeries(ctx, target, 0, count, slots, record)
}

func probeSeries(ctx context.Context, target Target, first, count int, slots chan struct{}, record func(ProbeResult, error, time.Time)) error {
	for attempt := first; attempt < count; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(ProbeInterval):
			}
		}
		if slots != nil {
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		result, err := (Prober{}).Probe(ctx, target.Endpoint)
		measuredAt := time.Now()
		if slots != nil {
			<-slots
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// A socket deadline can fire before the context timer runs.
		if deadline, ok := ctx.Deadline(); ok && !measuredAt.Before(deadline) {
			return context.DeadlineExceeded
		}
		record(result, err, measuredAt)
	}
	return nil
}

// BestAtLaunch returns a measured override for this launch only.
func BestAtLaunch(ctx context.Context, settings Settings) (Selection, bool) {
	if !settings.AutoRegion.Valid() || ctx.Err() != nil {
		return Selection{}, false
	}
	catalog, err := Fetch(ctx, settings.AutoRegion)
	if err != nil {
		return Selection{}, false
	}
	return bestInCatalog(ctx, settings, catalog)
}

func bestInCatalog(ctx context.Context, settings Settings, catalog Catalog) (Selection, bool) {
	targets := catalog.Targets(settings.AutoRegion, func(pool string) bool {
		return settings.IsExcluded(settings.AutoRegion, pool)
	})
	available := targets[:0]
	for _, target := range targets {
		if !settings.IsTunnelExcluded(settings.AutoRegion, target.Pool, target.Endpoint.Name, target.Endpoint.Address) {
			available = append(available, target)
		}
	}
	targets = available
	type job struct {
		target Target
		retry  bool
	}
	jobs := make(chan job, len(targets))
	for _, target := range targets {
		if launchSelection(target).Validate() == nil {
			jobs <- job{target: target}
		}
	}

	cache := NewCache()
	var mu sync.Mutex
	var workers sync.WaitGroup
	for range min(len(jobs), ProbeConcurrency) {
		workers.Go(func() {
			for ctx.Err() == nil {
				var j job
				select {
				case j = <-jobs:
				default:
					return
				}
				replied := false
				record := func(result ProbeResult, err error, at time.Time) {
					replied = err == nil
					mu.Lock()
					cache.Record(j.target, result, err, at)
					mu.Unlock()
				}
				if !j.retry {
					if ProbeSeries(ctx, j.target, 1, nil, record) != nil {
						return
					}
					if !replied {
						// Try untouched endpoints before spending four more probes on this one.
						j.retry = true
						jobs <- j
						continue
					}
				}
				if probeSeries(ctx, j.target, 1, SearchProbeCount, nil, record) != nil {
					return
				}
			}
		})
	}
	workers.Wait()

	now := time.Now()
	finished := targets[:0]
	for _, target := range targets {
		history := cache.Endpoints[target.Key()]
		if len(history.Samples) == SearchProbeCount && !history.IsLastTimeLimitReached {
			finished = append(finished, target)
		}
	}
	for _, result := range cache.Rank(finished, settings.TunnelSearch.Mode, catalog.ClientToTunnelRTTWeight, now) {
		if result.Metrics.Successes >= MinimumReplies {
			return launchSelection(result.Target), true
		}
	}
	return Selection{}, false
}

func launchSelection(t Target) Selection {
	return Selection{Region: t.Region, Pool: t.Pool, Name: t.Endpoint.Name, Address: t.Endpoint.Address}
}
