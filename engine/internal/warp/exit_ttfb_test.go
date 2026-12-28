package warp

import (
	"testing"
	"time"
)

func TestMedianInt64(t *testing.T) {
	cases := []struct {
		in   []int64
		want int64
	}{
		{[]int64{5}, 5},
		{[]int64{3, 1}, 2},
		{[]int64{300, 100, 200}, 200},
		{[]int64{400, 100, 300, 200}, 250},
	}
	for _, tc := range cases {
		before := append([]int64(nil), tc.in...)
		if got := medianInt64(tc.in); got != tc.want {
			t.Fatalf("medianInt64(%v) = %d, want %d", tc.in, got, tc.want)
		}
		for i := range before {
			if tc.in[i] != before[i] {
				t.Fatalf("medianInt64 mutated input: %v", tc.in)
			}
		}
	}
}

func TestExitTTFBScore(t *testing.T) {
	e := &exit{}
	if got := e.ttfbScore(); got != int64(24*time.Hour) {
		t.Fatalf("empty ttfbScore = %d, want 24h", got)
	}
	if med, n := e.ttfbMedian(); med != 0 || n != 0 {
		t.Fatalf("empty ttfbMedian = (%d, %d), want (0, 0)", med, n)
	}

	e.latency.Store(int64(500 * time.Millisecond))
	if got := e.ttfbScore(); got != int64(500*time.Millisecond) {
		t.Fatalf("latency fallback ttfbScore = %d, want 500ms", got)
	}

	e.recordTTFB(0)
	e.recordTTFB(-time.Millisecond)
	if e.ttfbCount() != 0 {
		t.Fatalf("non-positive samples recorded: count = %d", e.ttfbCount())
	}

	e.recordTTFB(400 * time.Millisecond)
	if got := e.ttfbScore(); got != int64(400*time.Millisecond) {
		t.Fatalf("single-sample ttfbScore = %d, want 400ms", got)
	}

	e.recordTTFB(200 * time.Millisecond)
	if got := e.ttfbScore(); got != int64(350*time.Millisecond) {
		t.Fatalf("EWMA ttfbScore = %d, want 350ms", got)
	}

	e.recordTTFB(600 * time.Millisecond)
	if med, n := e.ttfbMedian(); med != int64(400*time.Millisecond) || n != 3 {
		t.Fatalf("three-sample ttfbMedian = (%d, %d), want (400ms, 3)", med, n)
	}
	if got := e.ttfbScore(); got != int64(400*time.Millisecond) {
		t.Fatalf("median ttfbScore = %d, want 400ms", got)
	}
}

func TestExitTTFBWindowKeepsLatest(t *testing.T) {
	e := &exit{}
	for i := 1; i <= ttfbWindow+5; i++ {
		e.recordTTFB(time.Duration(i) * 100 * time.Millisecond)
	}
	if got := e.ttfbCount(); got != ttfbWindow {
		t.Fatalf("ttfbCount = %d, want %d", got, ttfbWindow)
	}
	want := int64(1150 * time.Millisecond)
	if med, n := e.ttfbMedian(); med != want || n != ttfbWindow {
		t.Fatalf("windowed ttfbMedian = (%d, %d), want (%d, %d)", med, n, want, ttfbWindow)
	}
	if got := e.ttfbScore(); got != want {
		t.Fatalf("windowed ttfbScore = %d, want %d", got, want)
	}
}
