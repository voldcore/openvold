package gateway

import (
	"context"
	"time"

	"github.com/openvold-official/openvold/engine/internal/httpx"
	"github.com/openvold-official/openvold/engine/internal/warp"
)

const (
	warpWarmupInterval = 20 * time.Second
	warpWarmupTimeout  = 8 * time.Second
	warpWarmConns      = 2
)

func (g *Gateway) StartWarpWarmup(ctx context.Context) {
	if g == nil || g.warp == nil {
		return
	}
	g.warp.SetActiveHook(func(lease *warp.Lease) {
		go g.warmWarpLease(ctx, lease)
	})
	go func() {
		defer g.pruneWarpClients(nil)
		g.warmWarpExits(ctx)
		ticker := time.NewTicker(warpWarmupInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				g.warmWarpExits(ctx)
			}
		}
	}()
}

func (g *Gateway) warmWarpExits(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	g.pruneWarpClients(g.warp.ActiveIDs())
	for _, lease := range g.warp.ActiveLeases() {
		go g.warmWarpLease(ctx, lease)
	}
}

func (g *Gateway) warmWarpLease(ctx context.Context, lease *warp.Lease) {
	defer lease.Release()
	if ctx.Err() != nil {
		return
	}
	targets := g.anonymousUpstreams()
	if len(targets) == 0 {
		return
	}
	target := targets[0]
	set, err := g.warpClientSet(lease)
	if err != nil || set.bun == nil {
		return
	}
	transport, ok := set.bun.Transport.(*httpx.BunTransport)
	if !ok {
		return
	}
	warmCtx, cancel := context.WithTimeout(ctx, warpWarmupTimeout)
	defer cancel()
	for transport.IdleCount(target) < warpWarmConns {
		if warmCtx.Err() != nil {
			return
		}
		started := time.Now()
		if err := transport.Warm(warmCtx, target); err != nil {
			return
		}
		g.warp.ObserveLatency(lease, time.Since(started))
	}
}

func (g *Gateway) pruneWarpClients(active map[string]bool) {
	g.warpClientsMu.Lock()
	var stale []*warpClientSet
	for id, set := range g.warpClients {
		if !active[id] {
			delete(g.warpClients, id)
			stale = append(stale, set)
		}
	}
	g.warpClientsMu.Unlock()
	for _, set := range stale {
		set.closeIdle()
	}
}
