// Package leaderboard keeps the hall of fame: the best session scores of named players on both
// factions, shown in the lobby.
package leaderboard

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/db"

	"app/arena"
)

const (
	// Size is how many scores the board shows.
	Size = 10
	// loadWait is how long the lobby waits for the saved scores before showing what this process
	// has, so a sleeping or stuck database never holds up the page.
	loadWait = 2 * time.Second
	// loadTimeout leaves room for a sleeping database to wake up.
	loadTimeout = 10 * time.Second
	// retryAfter is how long a failed load waits before the next try, so a database that is down
	// doesn't make every lobby visit wait loadWait.
	retryAfter = 30 * time.Second
)

// Entry is one player's best score on one faction.
type Entry struct {
	Name    string        `json:"name"`
	Faction arena.Faction `json:"faction"`
	Score   uint32        `json:"score"`
}

type key struct {
	name    string
	faction arena.Faction
}

// Board holds the best scores in memory, so showing it never waits on the database. The arena
// records every named human once a second, and Save writes only the entries that changed.
type Board struct {
	mu      sync.Mutex
	entries []Entry
	unsaved map[key]bool
	loaded  bool
	// loading is closed when the load in progress finishes, and nil when none is running.
	loading chan struct{}
	// failedAt is when the last load failed.
	failedAt time.Time
}

// New returns an empty board.
func New() *Board {
	return &Board{unsaved: map[key]bool{}}
}

// Record puts a score on the board when it beats the player's best and the last place.
func (b *Board) Record(e Entry) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.add(e) {
		b.unsaved[key{e.Name, e.Faction}] = true
	}
}

// Top returns the board, best first. Until the saved scores have loaded, it starts one load and
// waits up to loadWait for it, so the board survives deploys without letting the database slow
// the lobby down.
func (b *Board) Top(ctx context.Context) []Entry {
	if done := b.load(ctx); done != nil {
		select {
		case <-done:
		case <-time.After(loadWait):
		case <-ctx.Done():
		}
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	return slices.Clone(b.entries)
}

// Save writes the entries that changed since the last save, keeping each player's best score.
// Entries that fail to save are tried again next time.
func (b *Board) Save(ctx context.Context) error {
	entries := b.takeUnsaved()
	if config.From(ctx).Database.URL == "" {
		return nil
	}
	if len(entries) == 0 {
		return nil
	}

	rows := make([]db.Values, 0, len(entries))
	for _, e := range entries {
		rows = append(rows, db.Values{"name": e.Name, "faction": string(e.Faction), "score": e.Score})
	}
	_, err := db.Table("scores").UpsertSet(ctx, rows, []string{"name", "faction"}, db.Values{
		"score": db.Raw("case when ? > scores.score then ? else scores.score end", db.Excluded("score"), db.Excluded("score")),
	})
	if err != nil {
		b.mu.Lock()
		for _, e := range entries {
			b.unsaved[key{e.Name, e.Faction}] = true
		}
		b.mu.Unlock()

		return fmt.Errorf("leaderboard: save scores: %w", err)
	}

	return nil
}

// load reads the saved scores in the background the first time, merging them with the scores
// this process has seen. It returns a channel that closes when the load finishes, or nil when
// there is nothing to wait for. A failed load is logged and tried again on the next call.
func (b *Board) load(ctx context.Context) <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.loaded || config.From(ctx).Database.URL == "" || time.Since(b.failedAt) < retryAfter {
		return nil
	}
	if b.loading != nil {
		return b.loading
	}

	done := make(chan struct{})
	b.loading = done
	// Not laravel.Background: that would leave the test's database transaction behind.
	go func() {
		defer close(done)
		defer func() {
			if err := recover(); err != nil {
				slog.ErrorContext(ctx, "Loading the hall of fame panicked.", "panic", err)
			}
		}()

		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), loadTimeout)
		defer cancel()
		saved, err := db.Table("scores").Select("name", "faction", "score").OrderByDesc("score").Limit(Size).Get[Entry](ctx)

		b.mu.Lock()
		defer b.mu.Unlock()

		b.loading = nil
		if err != nil {
			b.failedAt = time.Now()
			slog.WarnContext(ctx, "The hall of fame couldn't be loaded.", "error", err)

			return
		}
		for _, e := range saved {
			b.add(e)
		}
		b.loaded = true
	}()

	return done
}

// takeUnsaved returns the changed entries still on the board and forgets that they changed.
func (b *Board) takeUnsaved() []Entry {
	b.mu.Lock()
	defer b.mu.Unlock()

	var entries []Entry
	for _, e := range b.entries {
		if b.unsaved[key{e.Name, e.Faction}] {
			entries = append(entries, e)
		}
	}
	clear(b.unsaved)

	return entries
}

// add merges e into the board and reports whether the board changed. The caller holds the lock.
func (b *Board) add(e Entry) bool {
	if e.Score == 0 {
		return false
	}
	if i := slices.IndexFunc(b.entries, func(other Entry) bool { return other.Name == e.Name && other.Faction == e.Faction }); i >= 0 {
		if b.entries[i].Score >= e.Score {
			return false
		}
		b.entries[i].Score = e.Score
	} else if len(b.entries) < Size {
		b.entries = append(b.entries, e)
	} else if e.Score > b.entries[len(b.entries)-1].Score {
		b.entries[len(b.entries)-1] = e
	} else {
		return false
	}

	slices.SortStableFunc(b.entries, func(x, y Entry) int { return cmp.Compare(y.Score, x.Score) })

	return true
}
