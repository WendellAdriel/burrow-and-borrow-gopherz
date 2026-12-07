package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/arena"
	"app/battles"
)

type Services struct {
	// Arena is the Gopherz side of the war.
	Arena *arena.Arena
	// Battles saves the war's battles to the database.
	Battles *battles.Store
	// ClientURL is where visitors land: the Burrow & Borrow watch page.
	ClientURL string
	// LinkSecret is shared with the Crustaceanz server to authenticate the server-to-server link.
	LinkSecret string
	// PeerURL is the Crustaceanz server's link endpoint, such as wss://crustaceanz.laravel.cloud/link.
	PeerURL string
}

func New(env *config.Env, app *laravel.App) Services {
	world := arena.New(arena.Config{
		BaseTroops:    env.Int("WAR_BASE_TROOPS", 20),
		MaxTroops:     env.Int("WAR_MAX_TROOPS", 200),
		MaxPerAddress: env.Int("ARENA_MAX_PER_IP", 20),
		MaxViewers:    env.Int("WAR_MAX_VIEWERS", 500),
	})

	return Services{
		Arena:      world,
		Battles:    battles.New(),
		ClientURL:  env.String("CLIENT_URL", "https://burrow-and-borrow.laravel.cloud"),
		LinkSecret: env.String("ARENA_LINK_SECRET", ""),
		PeerURL:    env.String("PEER_URL", ""),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
