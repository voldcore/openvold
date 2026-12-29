package dashboard

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func recordAt(store *Store, when time.Time, r Record) {
	r.Time = when
	store.Record(r)
}

func TestStoreRecordsTotalsFeedAndSaves(t *testing.T) {
	store, err := Open("", nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	base := time.Date(2026, 12, 29, 12, 0, 0, 0, time.Local)
	store.now = func() time.Time { return base }

	recordAt(store, base, Record{Model: "glm-5", IPPrefix: "2a09:bac5:1::/64", InputTokens: 100, OutputTokens: 50, TotalTokens: 150, LatencyMS: 900, TTFTMS: 300, Status: 200, Success: true})
	recordAt(store, base.Add(time.Second), Record{Model: "glm-5", IPPrefix: "2a09:bac5:2::/64", InputTokens: 200, OutputTokens: 100, TotalTokens: 300, LatencyMS: 1200, TTFTMS: 500, Status: 200, Success: true})
	recordAt(store, base.Add(2*time.Second), Record{Model: "glm-5", IPPrefix: "2a09:bac5:3::/64", InputTokens: 10, OutputTokens: 5, TotalTokens: 15, LatencyMS: 700, TTFTMS: 200, Status: 200, Success: true, RateLimitRotations: 1})
	recordAt(store, base.Add(3*time.Second), Record{Model: "glm-5", IPPrefix: "2a09:bac5:4::/64", InputTokens: 0, OutputTokens: 0, TotalTokens: 0, LatencyMS: 300, TTFTMS: 999, Status: 429, Success: false})

	snapshot := store.Snapshot()
	for name, totals := range map[string]Totals{"today": snapshot.Today, "all_time": snapshot.AllTime} {
		if totals.Requests != 4 || totals.Success != 3 || totals.Errors != 1 {
			t.Fatalf("%s request counts = %+v, want 4/3/1", name, totals)
		}
		if totals.InputTokens != 310 || totals.OutputTokens != 155 || totals.TotalTokens != 465 {
			t.Fatalf("%s token totals = %+v, want 310/155/465", name, totals)
		}
		if totals.AutoSaves != 1 {
			t.Fatalf("%s auto saves = %d, want 1", name, totals.AutoSaves)
		}
		if totals.TTFTCount != 3 || totals.TTFTTotalMS != 1000 {
			t.Fatalf("%s TTFT totals = %d/%d, want 3/1000", name, totals.TTFTCount, totals.TTFTTotalMS)
		}
		if totals.AvgTTFTMS < 333.3 || totals.AvgTTFTMS > 333.4 {
			t.Fatalf("%s avg TTFT = %f, want ~333.33", name, totals.AvgTTFTMS)
		}
	}

	if len(snapshot.Feed) != 4 {
		t.Fatalf("feed length = %d, want 4", len(snapshot.Feed))
	}
	wantKinds := []string{"error", "saved", "ok", "ok"}
	wantLabels := []string{"ERROR 429", "429 -> Смена IP", "200 OK", "200 OK"}
	wantPrefixes := []string{"2a09:bac5:4::/64", "2a09:bac5:3::/64", "2a09:bac5:2::/64", "2a09:bac5:1::/64"}
	for i, entry := range snapshot.Feed {
		if entry.Kind != wantKinds[i] || entry.StatusLabel != wantLabels[i] {
			t.Fatalf("feed[%d] kind/label = %q/%q, want %q/%q", i, entry.Kind, entry.StatusLabel, wantKinds[i], wantLabels[i])
		}
		if entry.IPPrefix != wantPrefixes[i] {
			t.Fatalf("feed[%d] prefix = %q, want %q", i, entry.IPPrefix, wantPrefixes[i])
		}
	}
	if snapshot.Feed[1].RateLimitRotations != 1 {
		t.Fatalf("saved entry rotations = %d, want 1", snapshot.Feed[1].RateLimitRotations)
	}

	nextDay := base.Add(24 * time.Hour)
	store.now = func() time.Time { return nextDay }
	recordAt(store, nextDay, Record{Model: "glm-5", InputTokens: 7, OutputTokens: 3, TotalTokens: 10, TTFTMS: 100, Status: 200, Success: true})
	snapshot = store.Snapshot()
	if snapshot.Today.Requests != 1 || snapshot.Today.TotalTokens != 10 || snapshot.Today.AutoSaves != 0 {
		t.Fatalf("next day today totals = %+v, want fresh day", snapshot.Today)
	}
	if snapshot.AllTime.Requests != 5 || snapshot.AllTime.TotalTokens != 475 {
		t.Fatalf("next day all-time totals = %+v, want accumulated", snapshot.AllTime)
	}
	if len(snapshot.Feed) != 5 {
		t.Fatalf("next day feed length = %d, want 5", len(snapshot.Feed))
	}
}

func TestStoreFeedKeepsLatestFifty(t *testing.T) {
	store, err := Open("", nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	base := time.Date(2026, 12, 29, 12, 0, 0, 0, time.Local)
	store.now = func() time.Time { return base }
	for i := 0; i < 60; i++ {
		recordAt(store, base.Add(time.Duration(i)*time.Second), Record{
			Model: "glm-5", TotalTokens: uint64(i), Status: 200, Success: true,
		})
	}
	snapshot := store.Snapshot()
	if len(snapshot.Feed) != feedLimit {
		t.Fatalf("feed length = %d, want %d", len(snapshot.Feed), feedLimit)
	}
	if snapshot.Feed[0].Tokens != 59 || snapshot.Feed[feedLimit-1].Tokens != 10 {
		t.Fatalf("feed window = first %d last %d, want 59..10", snapshot.Feed[0].Tokens, snapshot.Feed[feedLimit-1].Tokens)
	}
}

func TestStorePersistsAcrossReopenAndResets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stats.json")
	store, err := Open(path, nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	base := time.Now().Add(-time.Minute)
	recordAt(store, base, Record{Model: "glm-5", IPPrefix: "2a09:bac5:1::/64", InputTokens: 40, OutputTokens: 20, TotalTokens: 60, LatencyMS: 500, TTFTMS: 120, Status: 200, Success: true})
	recordAt(store, base.Add(time.Second), Record{Model: "glm-5", TotalTokens: 15, Status: 200, Success: true, RateLimitRotations: 1})
	store.Close()

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("stats file missing after Close: %v", err)
	}
	reopened, err := Open(path, nil)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	snapshot := reopened.Snapshot()
	if snapshot.AllTime.Requests != 2 || snapshot.AllTime.TotalTokens != 75 || snapshot.AllTime.AutoSaves != 1 {
		t.Fatalf("reopened all-time totals = %+v, want 2/75/1", snapshot.AllTime)
	}
	if len(snapshot.Feed) != 2 || snapshot.Feed[0].Kind != "saved" || snapshot.Feed[0].StatusLabel != "429 -> Смена IP" {
		t.Fatalf("reopened feed = %+v", snapshot.Feed)
	}
	if snapshot.Today.Requests != 2 {
		t.Fatalf("reopened today totals = %+v, want 2 requests", snapshot.Today)
	}

	reopened.Reset()
	snapshot = reopened.Snapshot()
	if snapshot.Today.Requests != 0 || snapshot.AllTime.Requests != 0 || len(snapshot.Feed) != 0 {
		t.Fatalf("after Reset snapshot = %+v, want empty", snapshot)
	}
	reopened.Close()

	again, err := Open(path, nil)
	if err != nil {
		t.Fatalf("reopen after reset: %v", err)
	}
	defer again.Close()
	snapshot = again.Snapshot()
	if snapshot.AllTime.Requests != 0 || len(snapshot.Feed) != 0 {
		t.Fatalf("reset was not persisted: %+v", snapshot)
	}
}

func TestStoreIgnoresCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stats.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path, nil)
	if err != nil {
		t.Fatalf("Open corrupt: %v", err)
	}
	defer store.Close()
	snapshot := store.Snapshot()
	if snapshot.AllTime.Requests != 0 || len(snapshot.Feed) != 0 {
		t.Fatalf("corrupt file produced data: %+v", snapshot)
	}
	recordAt(store, time.Now(), Record{Model: "glm-5", Status: 200, Success: true})
	if store.Snapshot().AllTime.Requests != 1 {
		t.Fatalf("store cannot record after corrupt file")
	}
}
