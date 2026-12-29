package warp

import (
	"context"
	"fmt"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"
)

func waitActive(t *testing.T, p *Pool, want int) Snapshot {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		snapshot := p.Snapshot()
		if snapshot.Active == want {
			return snapshot
		}
		if time.Now().After(deadline) {
			t.Fatalf("pool active = %d, want %d (snapshot %+v)", snapshot.Active, want, snapshot)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func fakeExitFactory() func(context.Context) (*exit, error) {
	var counter atomic.Int64
	return func(context.Context) (*exit, error) {
		index := counter.Add(1)
		return &exit{
			id:     fmt.Sprintf("node-%d", index),
			stack:  StackIPv6,
			egress: netip.MustParseAddr(fmt.Sprintf("2a09:bac5:%x:2969::%x", index, index+1)),
		}, nil
	}
}

func TestPoolKeepsThreeHotExitsAndReplacesOn429(t *testing.T) {
	if DefaultPoolSize != 3 {
		t.Fatalf("DefaultPoolSize = %d, want 3", DefaultPoolSize)
	}
	p, err := newPool(context.Background(), nil, DefaultPoolSize, fakeExitFactory())
	if err != nil {
		t.Fatalf("newPool: %v", err)
	}
	defer p.Close()

	snapshot := waitActive(t, p, 3)
	if snapshot.Size != 3 || snapshot.Preload != 3 || snapshot.Cooling != 0 {
		t.Fatalf("initial snapshot = %+v", snapshot)
	}

	lease, err := p.Acquire(context.Background())
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	target := lease.exit
	targetID := target.id
	oldPrefix := target.egressKey()
	lease.Release()

	p.ReportWithRetryAfter(&Lease{pool: p, exit: target}, 429, []byte(`{"error":"slow down"}`), 70*time.Minute)

	snapshot = waitActive(t, p, 3)
	if snapshot.Retirements != 1 {
		t.Fatalf("Retirements = %d, want 1", snapshot.Retirements)
	}
	if snapshot.Cooling != 0 || len(snapshot.Nodes) != 3 {
		t.Fatalf("replaced snapshot = %+v", snapshot)
	}
	for _, node := range snapshot.Nodes {
		if node.State == "cooling" || node.Prefix == oldPrefix {
			t.Fatalf("old/cooling node still listed: %+v", node)
		}
	}
	if snapshot.Prefix == oldPrefix {
		t.Fatalf("active prefix still %q after replacement", snapshot.Prefix)
	}
	p.mu.Lock()
	cooling := len(p.cooling)
	activeIDs := make(map[string]bool, len(p.active))
	for _, item := range p.active {
		activeIDs[item.id] = true
	}
	p.mu.Unlock()
	if cooling != 0 {
		t.Fatalf("cooling map has %d entries, want 0", cooling)
	}
	if activeIDs[targetID] {
		t.Fatalf("retired exit %s still active", targetID)
	}
}

func TestPoolManualRotateLeavesNoCooling(t *testing.T) {
	p, err := newPool(context.Background(), nil, DefaultPoolSize, fakeExitFactory())
	if err != nil {
		t.Fatalf("newPool: %v", err)
	}
	defer p.Close()
	waitActive(t, p, 3)

	before := p.Snapshot()
	if _, err := p.Rotate(context.Background(), "manual test"); err != nil {
		t.Fatalf("Rotate: %v", err)
	}
	snapshot := p.Snapshot()
	if snapshot.Active != 3 || snapshot.Cooling != 0 || len(snapshot.Nodes) != 3 {
		t.Fatalf("rotated snapshot = %+v", snapshot)
	}
	if snapshot.Prefix == before.Prefix {
		t.Fatalf("rotation kept prefix %q", snapshot.Prefix)
	}
	for _, node := range snapshot.Nodes {
		if node.State == "cooling" {
			t.Fatalf("manual rotation listed cooling node: %+v", node)
		}
	}
}
