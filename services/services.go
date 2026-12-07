package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/arena"
	"app/leaderboard"
)

type Services struct {
	// Arena is the Gopherz side of the shared arena.
	Arena *arena.Arena
	// Leaderboard is the hall of fame for both factions, fed by the arena once a second.
	Leaderboard *leaderboard.Board
	// ClientURL is where players land: the Burrow & Borrow client.
	ClientURL string
	// LinkSecret is shared with the Crustaceanz server to authenticate the server-to-server link.
	LinkSecret string
	// PeerURL is the Crustaceanz server's link endpoint, such as wss://crustaceanz.laravel.cloud/link.
	PeerURL string
}

func New(env *config.Env, app *laravel.App) Services {
	board := leaderboard.New()
	world := arena.New(arena.Config{
		BotsPerSide:   env.Int("ARENA_BOTS_PER_SIDE", 20),
		MaxPlayers:    env.Int("ARENA_MAX_PLAYERS", 40),
		MaxPerAddress: env.Int("ARENA_MAX_PER_IP", 20),
		Record: func(l arena.Leader) {
			board.Record(leaderboard.Entry{Name: l.Name, Faction: l.Faction, Score: l.Score})
		},
	})

	return Services{
		Arena:       world,
		Leaderboard: board,
		ClientURL:   env.String("CLIENT_URL", "https://burrow-and-borrow.laravel.cloud"),
		LinkSecret:  env.String("ARENA_LINK_SECRET", ""),
		PeerURL:     env.String("PEER_URL", ""),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
