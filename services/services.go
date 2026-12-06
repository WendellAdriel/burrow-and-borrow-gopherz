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
}

func New(env *config.Env, app *laravel.App) Services {
	return Services{
		ClientURL:  env.String("CLIENT_URL", "https://burrow-and-borrow.laravel.cloud"),
		LinkSecret: env.String("ARENA_LINK_SECRET", ""),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
