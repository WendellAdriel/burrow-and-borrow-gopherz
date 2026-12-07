package feature

import (
	"net/http"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/arena"
	"app/leaderboard"
	"app/services"
	"app/tests"
)

func TestTheHallOfFameKeepsEachPlayersBestSavedScoreAndServesIt(t *testing.T) {
	client := tests.New(t, laraveltest.RefreshDatabase, laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite:storage/test.sqlite"}))
	ctx := client.Context()
	if err := db.Table("scores").Insert(ctx, db.Values{"name": "Ada", "faction": "gopherz", "score": 90}); err != nil {
		t.Fatal(err)
	}

	board := services.From(ctx).Leaderboard
	board.Record(leaderboard.Entry{Name: "Ada", Faction: arena.FactionGopherz, Score: 40})
	board.Record(leaderboard.Entry{Name: "Ferris", Faction: arena.FactionCrustaceanz, Score: 60})
	if err := client.Tick("leaderboard-save"); err != nil {
		t.Fatal(err)
	}

	client.AssertDatabaseHas("scores", db.Values{"name": "Ada", "faction": "gopherz", "score": 90})
	client.AssertDatabaseHas("scores", db.Values{"name": "Ferris", "faction": "crustaceanz", "score": 60})

	board.Record(leaderboard.Entry{Name: "Ferris", Faction: arena.FactionCrustaceanz, Score: 75})
	if err := client.Tick("leaderboard-save"); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("scores", db.Values{"name": "Ferris", "faction": "crustaceanz", "score": 75})

	reloaded := leaderboard.New().Top(ctx)
	want := []leaderboard.Entry{{Name: "Ada", Faction: arena.FactionGopherz, Score: 90}, {Name: "Ferris", Faction: arena.FactionCrustaceanz, Score: 75}}
	if len(reloaded) != 2 || reloaded[0] != want[0] || reloaded[1] != want[1] {
		t.Fatalf("reloaded board = %v, want %v", reloaded, want)
	}

	client.Get("/leaderboard").
		AssertStatus(http.StatusOK).
		AssertHeader("Access-Control-Allow-Origin", tests.ClientURL).
		AssertJSONPath("top.0.name", "Ada").
		AssertJSONPath("top.0.score", 90.0).
		AssertJSONPath("top.1.faction", "crustaceanz")
}

func TestAnEmptyHallOfFameIsAnEmptyList(t *testing.T) {
	client := tests.New(t)

	client.Get("/leaderboard").
		AssertStatus(http.StatusOK).
		AssertExactJSON(map[string]any{"top": []any{}})
}
