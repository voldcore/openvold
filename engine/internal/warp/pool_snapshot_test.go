package warp

import (
	"net/netip"
	"testing"
	"time"
)

func TestExitNodeMetrics(t *testing.T) {
	e := &exit{}
	if ping, ttfb, samples := e.nodeMetrics(); ping != 0 || ttfb != 0 || samples != 0 {
		t.Fatalf("empty nodeMetrics = (%d, %d, %d), want zeros", ping, ttfb, samples)
	}
	e.latency.Store(int64(250 * time.Millisecond))
	e.recordTTFB(120 * time.Millisecond)
	e.recordTTFB(180 * time.Millisecond)
	ping, ttfb, samples := e.nodeMetrics()
	if ping != 250 || ttfb != 150 || samples != 2 {
		t.Fatalf("nodeMetrics = (%d, %d, %d), want (250, 150, 2)", ping, ttfb, samples)
	}
}

func TestPoolSnapshotNodes(t *testing.T) {
	inUse := &exit{egress: netip.MustParseAddr("2a09:bac5:5150:2969::420:4c"), refs: 1}
	inUse.latency.Store(int64(180 * time.Millisecond))
	inUse.recordTTFB(90 * time.Millisecond)
	standby := &exit{egress: netip.MustParseAddr("2a09:bac5:5152:2969::420:10")}
	until := time.Now().Add(2 * time.Minute)
	p := &Pool{
		stack:   StackIPv6,
		size:    3,
		preload: 2,
		active:  []*exit{inUse, standby},
		cooling: map[string]time.Time{"2a09:bac5:dead:beef::/64": until},
	}
	snapshot := p.Snapshot()
	if snapshot.Stack != "ipv6" || snapshot.Size != 3 || snapshot.Active != 2 || snapshot.Standby != 1 || snapshot.Cooling != 1 {
		t.Fatalf("snapshot counts = %+v", snapshot)
	}
	if snapshot.Prefix != "2a09:bac5:5150:2969::/64" {
		t.Fatalf("snapshot prefix = %q", snapshot.Prefix)
	}
	if len(snapshot.Egress) != 2 || snapshot.Egress[0] != "2a09:bac5:5150:2969::420:4c" {
		t.Fatalf("snapshot egress = %v", snapshot.Egress)
	}
	if len(snapshot.Nodes) != 3 {
		t.Fatalf("snapshot nodes = %d, want 3", len(snapshot.Nodes))
	}
	active := snapshot.Nodes[0]
	if active.State != "active" || active.Prefix != "2a09:bac5:5150:2969::/64" || active.Egress != "2a09:bac5:5150:2969::420:4c" || active.PingMS != 180 || active.TTFBMS != 90 || active.TTFBSamples != 1 {
		t.Fatalf("active node = %+v", active)
	}
	standbyNode := snapshot.Nodes[1]
	if standbyNode.State != "standby" || standbyNode.Prefix != "2a09:bac5:5152:2969::/64" {
		t.Fatalf("standby node = %+v", standbyNode)
	}
	cooling := snapshot.Nodes[2]
	if cooling.State != "cooling" || cooling.Prefix != "2a09:bac5:dead:beef::/64" || cooling.CoolingUntil == nil {
		t.Fatalf("cooling node = %+v", cooling)
	}
}

func TestPoolSnapshotFallsBackToCoolingPrefix(t *testing.T) {
	until := time.Now().Add(time.Minute)
	p := &Pool{
		stack:   StackIPv6,
		size:    2,
		cooling: map[string]time.Time{"2a09:bac5:dead:beef::/64": until, "2a09:bac5:0:1::/64": until},
	}
	snapshot := p.Snapshot()
	if snapshot.Active != 0 || snapshot.Cooling != 2 {
		t.Fatalf("cooling-only counts = %+v", snapshot)
	}
	if snapshot.Prefix != "2a09:bac5:0:1::/64" {
		t.Fatalf("cooling-only prefix = %q", snapshot.Prefix)
	}
	if len(snapshot.Nodes) != 2 || snapshot.Nodes[0].Prefix > snapshot.Nodes[1].Prefix {
		t.Fatalf("cooling nodes not sorted: %+v", snapshot.Nodes)
	}
}
