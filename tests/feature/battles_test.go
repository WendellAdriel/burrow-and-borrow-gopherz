package feature_test

import (
	"fmt"
	"net/http"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/arena"
	"app/battles"
	"app/tests"
)

const hour = int64(1_796_659_200) // 2026-12-07 16:00 UTC

// war stands in for the arena, handing the store the records a test gives it.
type war struct {
	id      int64
	records []arena.Record
	resumed []arena.Record
}

func (w *war) BattleID() int64 { return w.id }

func (w *war) TakeRecords() []arena.Record {
	records := w.records
	w.records = nil

	return records
}

func (w *war) Resume(r arena.Record) bool {
	if r.Stats.ID != w.id {
		return false
	}
	w.resumed = append(w.resumed, r)

	return true
}

func record(id int64, gopherz, crustaceanz int, finished bool) arena.Record {
	return arena.Record{
		Stats: arena.Battle{ID: id, Arena: arena.ArenaFor(id), Factions: map[arena.Faction]arena.Totals{
			arena.FactionGopherz: {Kills: gopherz}, arena.FactionCrustaceanz: {Kills: crustaceanz},
		}},
		Timeline:    []arena.Point{{Minute: 0}, {Minute: 1}},
		PeerProcess: "p1",
		Finished:    finished,
	}
}

func withDatabase(t *testing.T) *laraveltest.Client {
	t.Helper()

	return tests.New(t, laraveltest.RefreshDatabase, laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite:storage/test.sqlite"}))
}

func TestFinishedBattlesAreSavedWithTheirWinnerAndServed(t *testing.T) {
	client := withDatabase(t)
	w := &war{id: hour + 7200, records: []arena.Record{
		record(hour, 12, 9, true), record(hour+3600, 4, 4, true), record(hour+7200, 1, 0, false),
	}}
	if err := battles.New().Save(client.Context(), w); err != nil {
		t.Fatal(err)
	}

	client.AssertDatabaseHas("battles", db.Values{"id": hour, "status": "finished", "winner": "gopherz", "gopherz_kills": 12, "crustaceanz_kills": 9})
	client.AssertDatabaseHas("battles", db.Values{"id": hour + 3600, "winner": "draw"})
	client.AssertDatabaseHas("battles", db.Values{"id": hour + 7200, "status": "running"})

	client.Get("/battles").
		AssertOK().
		AssertHeader("Access-Control-Allow-Origin", tests.ClientURL).
		AssertJSONPath("battles.0.id", hour+3600).
		AssertJSONPath("battles.1.id", hour).
		AssertJSONPath("battles.1.kills.crustaceanz", 9).
		AssertJSONMissingPath("battles.2").
		AssertJSONPath("more", false)

	client.Get(fmt.Sprint("/battles/", hour)).
		AssertOK().
		AssertJSONPath("winner", "gopherz").
		AssertJSONPath("stats.factions.gopherz.kills", 12).
		AssertJSONPath("timeline.1.minute", 1)
	// The client is on another origin, so it can only tell a missing battle from a failure with CORS.
	client.Get(fmt.Sprint("/battles/", hour+7200)).
		AssertStatus(http.StatusNotFound).
		AssertHeader("Access-Control-Allow-Origin", tests.ClientURL)
	client.Get("/battles/nope").AssertStatus(http.StatusNotFound)
}

func TestClearingTheHistoryDeletesFinishedBattlesAndKeepsTheRunningOne(t *testing.T) {
	client := withDatabase(t)
	w := &war{id: hour + 7200, records: []arena.Record{
		record(hour, 12, 9, true), record(hour+3600, 3, 8, true), record(hour+7200, 1, 0, false),
	}}
	if err := battles.New().Save(client.Context(), w); err != nil {
		t.Fatal(err)
	}

	client.Command("battles:clear").AssertFailed()
	client.AssertDatabaseCount("battles", 3)

	client.Command("battles:clear --force").AssertSuccessful().AssertOutputContains("Deleted 2 finished battles")
	client.AssertDatabaseCount("battles", 1)
	client.AssertDatabaseHas("battles", db.Values{"id": hour + 7200, "status": "running"})
	client.Get("/battles").
		AssertJSONMissingPath("battles.0").
		AssertJSONPath("arenas."+arena.ArenaFor(hour)+".gopherz", 0)
}

func TestTheHistoryPagesTwentyBattlesAtATime(t *testing.T) {
	client := withDatabase(t)
	w := &war{id: hour + 21*3600}
	for i := range int64(21) {
		w.records = append(w.records, record(hour+i*3600, 1, 0, true))
	}
	if err := battles.New().Save(client.Context(), w); err != nil {
		t.Fatal(err)
	}

	client.Get("/battles").AssertJSONPath("battles.19.id", hour+3600).AssertJSONMissingPath("battles.20").AssertJSONPath("more", true)
	client.Get("/battles?page=2").AssertJSONPath("battles.0.id", hour).AssertJSONPath("page", 2).AssertJSONPath("more", false)
}

func TestOnBootTheRunningBattleResumesAndAnEarlierOneIsClosed(t *testing.T) {
	client := withDatabase(t)
	ctx := client.Context()
	store := battles.New()
	if err := store.Save(ctx, &war{id: hour + 3600, records: []arena.Record{record(hour, 3, 5, false), record(hour+3600, 2, 1, false)}}); err != nil {
		t.Fatal(err)
	}

	booted := &war{id: hour + 3600, records: []arena.Record{record(hour+3600, 0, 0, false)}}
	if err := battles.New().Save(ctx, booted); err != nil {
		t.Fatal(err)
	}

	if len(booted.resumed) != 1 || booted.resumed[0].Stats.Factions[arena.FactionGopherz].Kills != 2 || booted.resumed[0].PeerProcess != "p1" {
		t.Fatalf("resumed %+v, want the saved checkpoint of the running hour", booted.resumed)
	}
	client.AssertDatabaseHas("battles", db.Values{"id": hour, "status": "finished", "partial": true, "winner": "crustaceanz"})
}

func TestABootedBattleGetsBackEachCrustaceanzProcesssOwnReport(t *testing.T) {
	client := withDatabase(t)
	running := record(hour, 3, 105, false)
	running.PeerProcess = "p2"
	running.PeerReports = map[string]arena.LinkStats{
		"p1": {Process: "p1", Totals: arena.Totals{Kills: 100}},
		"p2": {Process: "p2", Totals: arena.Totals{Kills: 5}},
	}
	if err := battles.New().Save(client.Context(), &war{id: hour, records: []arena.Record{running}}); err != nil {
		t.Fatal(err)
	}

	booted := &war{id: hour}
	if err := battles.New().Save(client.Context(), booted); err != nil {
		t.Fatal(err)
	}

	if len(booted.resumed) != 1 || booted.resumed[0].PeerReports["p1"].Totals.Kills != 100 || booted.resumed[0].PeerReports["p2"].Totals.Kills != 5 {
		t.Fatalf("resumed %+v, want both processes' own reports back", booted.resumed)
	}
}

func TestTheHistoryShowsEachBattlesArenaAndTheRecordOnEveryArena(t *testing.T) {
	client := withDatabase(t)
	// From 16:00 the hours fight on snow, swamp, ruins, forest, desert, then snow again.
	w := &war{id: hour + 6*3600, records: []arena.Record{
		record(hour, 5, 2, true), record(hour+3600, 1, 4, true), record(hour+2*3600, 3, 3, true),
		record(hour+3*3600, 0, 1, true), record(hour+4*3600, 2, 0, true), record(hour+5*3600, 0, 6, true),
		record(hour+6*3600, 9, 0, false),
	}}
	if err := battles.New().Save(client.Context(), w); err != nil {
		t.Fatal(err)
	}

	client.AssertDatabaseHas("battles", db.Values{"id": hour + 3600, "arena": "swamp"})
	client.Get("/battles").
		AssertOK().
		AssertJSONPath("battles.0.arena", "snow").
		AssertJSONPath("battles.3.arena", "ruins").
		AssertJSONPath("arenas.snow.gopherz", 1).
		AssertJSONPath("arenas.snow.crustaceanz", 1).
		AssertJSONPath("arenas.ruins.draws", 1).
		AssertJSONPath("arenas.forest.crustaceanz", 1).
		AssertJSONPath("arenas.desert.gopherz", 1).
		AssertJSONPath("arenas.swamp.crustaceanz", 1).
		AssertJSONPath("arenas.swamp.gopherz", 0)
	client.Get(fmt.Sprint("/battles/", hour+3600)).AssertJSONPath("arena", "swamp")
}
