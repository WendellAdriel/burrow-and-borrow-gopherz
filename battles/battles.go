// Package battles saves the war's battles to the database: the running one every minute, so a
// restart resumes it, and each finished one for the history page.
package battles

import (
	"context"
	"fmt"
	"sync"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/db"

	"app/arena"
)

const (
	running  = "running"
	finished = "finished"
)

// Battlefield is the war the store saves; *arena.Arena is the real one.
type Battlefield interface {
	BattleID() int64
	TakeRecords() []arena.Record
	Resume(arena.Record) bool
}

// Row is a battle in the battles table.
type Row struct {
	ID               int64
	Arena            string
	StartedAt        time.Time
	EndedAt          *time.Time
	Status           string
	Winner           *string
	GopherzKills     int
	CrustaceanzKills int
	Partial          bool
	PeerProcess      string
	PeerReports      *db.JSON[map[string]arena.LinkStats]
	Stats            db.JSON[arena.Battle]
	Timeline         db.JSON[[]arena.Point]
}

// Summary is a finished battle in the history list.
type Summary struct {
	ID        int64                 `json:"id"`
	Arena     string                `json:"arena"`
	StartedAt time.Time             `json:"startedAt"`
	EndedAt   *time.Time            `json:"endedAt"`
	Winner    *string               `json:"winner"`
	Kills     map[arena.Faction]int `json:"kills"`
	Partial   bool                  `json:"partial"`
}

// Detail is one finished battle with its stats at the end and its timeline.
type Detail struct {
	Summary
	Stats    arena.Battle  `json:"stats"`
	Timeline []arena.Point `json:"timeline"`
}

func (r Row) Summary() Summary {
	return Summary{
		ID: r.ID, Arena: r.Arena, StartedAt: r.StartedAt, EndedAt: r.EndedAt, Winner: r.Winner, Partial: r.Partial,
		Kills: map[arena.Faction]int{arena.FactionGopherz: r.GopherzKills, arena.FactionCrustaceanz: r.CrustaceanzKills},
	}
}

func (r Row) Detail() Detail {
	return Detail{Summary: r.Summary(), Stats: r.Stats.V, Timeline: r.Timeline.V}
}

// Store writes battle records off the war's step, keeping the ones that failed to save for the
// next try.
type Store struct {
	mu      sync.Mutex
	resumed bool
	// merged are the checkpoints already added to the war, so a resume retried after a failed
	// save never adds one twice.
	merged  map[int64]bool
	pending map[int64]arena.Record
}

func New() *Store {
	return &Store{merged: map[int64]bool{}, pending: map[int64]arena.Record{}}
}

// Save writes the battle records the war produced since the last call. The first save adds each
// battle a restart left running to the war, when the war still has it, and closes the others with
// their last checkpoint. Until that succeeds the war keeps its records, so a fresh checkpoint never
// overwrites a saved one. A tick runs it once a second.
func (s *Store) Save(ctx context.Context, war Battlefield) error {
	if config.From(ctx).Database.URL == "" {
		war.TakeRecords()

		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.resumed {
		if err := s.resume(ctx, war); err != nil {
			return err
		}
		s.resumed = true
	}
	for _, r := range war.TakeRecords() {
		if old, ok := s.pending[r.Stats.ID]; !ok || !old.Finished {
			s.pending[r.Stats.ID] = r
		}
	}
	for id, r := range s.pending {
		if err := save(ctx, r); err != nil {
			return err
		}
		delete(s.pending, id)
	}

	return nil
}

func (s *Store) resume(ctx context.Context, war Battlefield) error {
	rows, err := db.Table("battles").WhereEq("status", running).Get[Row](ctx)
	if err != nil {
		return fmt.Errorf("battles: read the running battles: %w", err)
	}

	for _, row := range rows {
		if s.merged[row.ID] {
			continue
		}
		r := arena.Record{Stats: row.Stats.V, Timeline: row.Timeline.V, PeerProcess: row.PeerProcess}
		if row.PeerReports != nil {
			r.PeerReports = row.PeerReports.V
		}
		if war.Resume(r) {
			s.merged[row.ID] = true

			continue
		}
		r.Finished, r.Partial = true, true
		if err := save(ctx, r); err != nil {
			return err
		}
	}

	return nil
}

// Record is how many battles each side won, and how many were drawn, on one arena.
type Record struct {
	Gopherz     int `json:"gopherz"`
	Crustaceanz int `json:"crustaceanz"`
	Draws       int `json:"draws"`
}

// Records counts the finished battles' winners on every arena, with zeros for an arena not fought
// on yet.
func Records(ctx context.Context) (map[string]Record, error) {
	type tally struct {
		Arena   string
		Winner  string
		Battles int
	}
	tallies, err := db.Table("battles").Select("arena", "winner").SelectRaw("count(*) as battles").
		WhereEq("status", finished).GroupBy("arena", "winner").Get[tally](ctx)
	if err != nil {
		return nil, fmt.Errorf("battles: count the winners per arena: %w", err)
	}

	records := make(map[string]Record, len(arena.Arenas))
	for _, name := range arena.Arenas {
		records[name] = Record{}
	}
	for _, t := range tallies {
		r := records[t.Arena]
		switch t.Winner {
		case string(arena.FactionGopherz):
			r.Gopherz += t.Battles
		case string(arena.FactionCrustaceanz):
			r.Crustaceanz += t.Battles
		default:
			r.Draws += t.Battles
		}
		records[t.Arena] = r
	}

	return records, nil
}

// Clear deletes every finished battle, which empties the history and the record on every arena,
// and reports how many it deleted. The running battle keeps its checkpoint.
func Clear(ctx context.Context) (int64, error) {
	deleted, err := db.Table("battles").WhereEq("status", finished).Delete(ctx)
	if err != nil {
		return 0, fmt.Errorf("battles: clear the finished battles: %w", err)
	}

	return deleted, nil
}

func save(ctx context.Context, r arena.Record) error {
	id := r.Stats.ID
	// A record with no arena, such as a hand-made one, takes its hour's.
	name := r.Stats.Arena
	if name == "" {
		name = arena.ArenaFor(id)
	}
	values := db.Values{
		"id": id, "arena": name, "started_at": time.Unix(id, 0).UTC(), "ended_at": nil, "status": running, "winner": nil,
		"gopherz_kills":     r.Stats.Factions[arena.FactionGopherz].Kills,
		"crustaceanz_kills": r.Stats.Factions[arena.FactionCrustaceanz].Kills,
		"partial":           r.Partial, "peer_process": r.PeerProcess, "peer_reports": db.NewJSON(r.PeerReports),
		"stats": db.NewJSON(r.Stats), "timeline": db.NewJSON(r.Timeline),
	}
	if r.Timeline == nil {
		values["timeline"] = db.NewJSON([]arena.Point{})
	}
	if r.Finished {
		values["status"], values["winner"], values["ended_at"] = finished, r.Winner(), time.Unix(id, 0).UTC().Add(time.Hour)
	}

	if _, err := db.Table("battles").Upsert(ctx, []db.Values{values}, []string{"id"}, nil); err != nil {
		return fmt.Errorf("battles: save battle %d: %w", id, err)
	}

	return nil
}
