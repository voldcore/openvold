package dashboard

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	feedLimit    = 50
	saveInterval = time.Second
	statsVersion = 1
)

type Totals struct {
	InputTokens  uint64  `json:"input_tokens"`
	OutputTokens uint64  `json:"output_tokens"`
	TotalTokens  uint64  `json:"total_tokens"`
	Requests     uint64  `json:"requests"`
	Success      uint64  `json:"success"`
	Errors       uint64  `json:"errors"`
	AutoSaves    uint64  `json:"auto_saves"`
	TTFTCount    uint64  `json:"ttft_count"`
	TTFTTotalMS  uint64  `json:"ttft_total_ms"`
	AvgTTFTMS    float64 `json:"avg_ttft_ms"`
}

func (t *Totals) recompute() {
	if t.TTFTCount == 0 {
		t.AvgTTFTMS = 0
		return
	}
	t.AvgTTFTMS = float64(t.TTFTTotalMS) / float64(t.TTFTCount)
}

type Entry struct {
	Time               time.Time `json:"time"`
	Model              string    `json:"model"`
	IPPrefix           string    `json:"ip_prefix"`
	Tier               string    `json:"tier,omitempty"`
	InputTokens        uint64    `json:"input_tokens"`
	OutputTokens       uint64    `json:"output_tokens"`
	Tokens             uint64    `json:"tokens"`
	LatencyMS          int64     `json:"latency_ms"`
	TTFTMS             int64     `json:"ttft_ms,omitempty"`
	Status             int       `json:"status"`
	Kind               string    `json:"kind"`
	StatusLabel        string    `json:"status_label"`
	RateLimitRotations int       `json:"rate_limit_rotations,omitempty"`
}

type Snapshot struct {
	Today   Totals  `json:"today"`
	AllTime Totals  `json:"all_time"`
	Feed    []Entry `json:"feed"`
}

type Record struct {
	Time               time.Time
	Model              string
	IPPrefix           string
	Tier               string
	InputTokens        uint64
	OutputTokens       uint64
	TotalTokens        uint64
	LatencyMS          int64
	TTFTMS             int64
	Status             int
	Success            bool
	RateLimitRotations int
}

type persisted struct {
	Version   int     `json:"version"`
	TodayDate string  `json:"today_date"`
	Today     Totals  `json:"today"`
	AllTime   Totals  `json:"all_time"`
	Feed      []Entry `json:"feed"`
}

type Store struct {
	path string
	log  *slog.Logger
	now  func() time.Time

	mu        sync.Mutex
	data      persisted
	dirty     bool
	closed    bool
	lastWarn  time.Time
	stop      chan struct{}
	done      chan struct{}
	closeOnce sync.Once
}

func DefaultPath() string {
	if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
		return filepath.Join(dir, "openvold", "stats.json")
	}
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "openvold", "stats.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".openvold", "stats.json")
}

func Open(path string, log *slog.Logger) (*Store, error) {
	store := &Store{path: path, log: log, now: time.Now, data: persisted{Version: statsVersion, Feed: []Entry{}}}
	if path != "" {
		raw, err := os.ReadFile(path)
		switch {
		case err == nil:
			if len(bytes.TrimSpace(raw)) > 0 {
				if unmarshalErr := json.Unmarshal(raw, &store.data); unmarshalErr != nil {
					store.warnLocked("stats file ignored", "path", path, "error", unmarshalErr)
					store.data = persisted{Version: statsVersion, Feed: []Entry{}}
					store.dirty = true
				}
			}
		case os.IsNotExist(err):
		default:
			return nil, err
		}
	}
	store.mu.Lock()
	store.normalizeLocked()
	store.mu.Unlock()
	if path != "" {
		store.stop = make(chan struct{})
		store.done = make(chan struct{})
		go store.loop()
	}
	return store, nil
}

func (s *Store) normalizeLocked() {
	s.data.Version = statsVersion
	if len(s.data.Feed) > feedLimit {
		s.data.Feed = append([]Entry(nil), s.data.Feed[len(s.data.Feed)-feedLimit:]...)
	}
	if s.data.Feed == nil {
		s.data.Feed = []Entry{}
	}
	today := s.dayKey(s.now())
	if s.data.TodayDate == "" {
		s.data.TodayDate = today
	}
	if s.data.TodayDate != today {
		s.data.TodayDate = today
		s.data.Today = Totals{}
		s.dirty = true
	}
	s.data.Today.recompute()
	s.data.AllTime.recompute()
}

func (s *Store) dayKey(t time.Time) string {
	return t.Local().Format("2006-01-02")
}

func (s *Store) Record(r Record) {
	if s == nil {
		return
	}
	now := s.now()
	eventTime := r.Time
	if eventTime.IsZero() {
		eventTime = now
	}
	eventTime = eventTime.UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	day := s.dayKey(now)
	if s.data.TodayDate != day {
		s.data.TodayDate = day
		s.data.Today = Totals{}
	}
	saved := r.Success && r.RateLimitRotations > 0
	apply := func(t *Totals) {
		t.Requests++
		if r.Success {
			t.Success++
		} else {
			t.Errors++
		}
		t.InputTokens += r.InputTokens
		t.OutputTokens += r.OutputTokens
		t.TotalTokens += r.TotalTokens
		if saved {
			t.AutoSaves++
		}
		if r.Success && r.TTFTMS > 0 {
			t.TTFTCount++
			t.TTFTTotalMS += uint64(r.TTFTMS)
			t.recompute()
		}
	}
	apply(&s.data.Today)
	apply(&s.data.AllTime)
	entry := feedEntry(r, eventTime, saved)
	if len(s.data.Feed) >= feedLimit {
		copy(s.data.Feed, s.data.Feed[1:])
		s.data.Feed[len(s.data.Feed)-1] = entry
	} else {
		s.data.Feed = append(s.data.Feed, entry)
	}
	s.dirty = true
}

func feedEntry(r Record, eventTime time.Time, saved bool) Entry {
	entry := Entry{
		Time: eventTime, Model: r.Model, IPPrefix: r.IPPrefix, Tier: r.Tier,
		InputTokens: r.InputTokens, OutputTokens: r.OutputTokens, Tokens: r.TotalTokens,
		LatencyMS: r.LatencyMS, TTFTMS: r.TTFTMS, Status: r.Status, RateLimitRotations: r.RateLimitRotations,
	}
	switch {
	case saved:
		entry.Kind = "saved"
		entry.StatusLabel = "429 -> Смена IP"
	case r.Success:
		entry.Kind = "ok"
		entry.StatusLabel = fmt.Sprintf("%d OK", max(r.Status, 200))
	default:
		entry.Kind = "error"
		switch {
		case r.Status >= 400:
			entry.StatusLabel = fmt.Sprintf("ERROR %d", r.Status)
		case r.Status >= 200:
			entry.StatusLabel = "STREAM ERROR"
		default:
			entry.StatusLabel = "ERROR"
		}
	}
	return entry
}

func (s *Store) Snapshot() Snapshot {
	if s == nil {
		return Snapshot{Feed: []Entry{}}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	today := s.data.Today
	if s.data.TodayDate != s.dayKey(s.now()) {
		today = Totals{}
	}
	today.recompute()
	all := s.data.AllTime
	all.recompute()
	feed := make([]Entry, 0, len(s.data.Feed))
	for index := len(s.data.Feed) - 1; index >= 0; index-- {
		feed = append(feed, s.data.Feed[index])
	}
	return Snapshot{Today: today, AllTime: all, Feed: feed}
}

func (s *Store) Reset() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.data = persisted{Version: statsVersion, TodayDate: s.dayKey(now), Feed: []Entry{}}
	s.dirty = true
	s.saveLocked()
}

func (s *Store) loop() {
	defer close(s.done)
	ticker := time.NewTicker(saveInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-ticker.C:
			s.mu.Lock()
			if s.dirty && !s.closed {
				s.saveLocked()
			}
			s.mu.Unlock()
		}
	}
}

func (s *Store) Close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() {
		if s.stop != nil {
			close(s.stop)
			<-s.done
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.closed = true
		if s.dirty && s.path != "" {
			s.saveLocked()
		}
	})
}

func (s *Store) saveLocked() {
	if s.path == "" {
		s.dirty = false
		return
	}
	data, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		s.warnLocked("stats could not be encoded", "error", err)
		return
	}
	data = append(data, '\n')
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		s.warnLocked("stats directory could not be created", "path", dir, "error", err)
		return
	}
	temp, err := os.CreateTemp(dir, ".stats-*.tmp")
	if err != nil {
		s.warnLocked("stats temp file could not be created", "path", dir, "error", err)
		return
	}
	tempPath := temp.Name()
	_, writeErr := temp.Write(data)
	closeErr := temp.Close()
	if writeErr == nil {
		writeErr = closeErr
	}
	if writeErr == nil {
		writeErr = os.Rename(tempPath, s.path)
	}
	if writeErr != nil {
		_ = os.Remove(tempPath)
		s.warnLocked("stats could not be saved", "path", s.path, "error", writeErr)
		return
	}
	s.dirty = false
}

func (s *Store) warnLocked(message string, args ...any) {
	if s == nil || s.log == nil {
		return
	}
	now := time.Now()
	if !s.lastWarn.IsZero() && now.Sub(s.lastWarn) < 30*time.Second {
		return
	}
	s.lastWarn = now
	s.log.Warn(message, append([]any{"component", "dashboard", "event", "stats_persist_failed"}, args...)...)
}
