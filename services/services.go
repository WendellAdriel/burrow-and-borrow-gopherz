package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type Services struct {
	// ClientURL is where players land: the Burrow & Borrow client.
	ClientURL string
	// LinkSecret is shared with the Crustaceanz server to authenticate the server-to-server link.
	LinkSecret string
	// PeerURL is the Crustaceanz server's link endpoint, such as wss://crustaceanz.laravel.cloud/link.
	PeerURL string
}

func New(env *config.Env, app *laravel.App) Services {
	return Services{
		ClientURL:  env.String("CLIENT_URL", "https://burrow-and-borrow.laravel.cloud"),
		LinkSecret: env.String("ARENA_LINK_SECRET", ""),
		PeerURL:    env.String("PEER_URL", ""),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
