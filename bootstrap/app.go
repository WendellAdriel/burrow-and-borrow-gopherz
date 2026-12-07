package bootstrap

import (
	"context"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"

	"app/arena"
	"app/commands"
	"app/database/migrations"
	"app/routes"
	"app/services"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			Bare:   routes.Game,
			Health: "/up",
		},
		// Without DATABASE_URL, as in a local run, battles are not saved.
		Drivers:    []db.Driver{postgres.Driver},
		Migrations: migrations.All,

		Ticks: []laravel.Tick{
			{
				Name:  "arena-step",
				Every: time.Second / arena.TickRate,
				When:  onServer,
				Run: func(ctx context.Context) error {
					services.From(ctx).Arena.Step()

					return nil
				},
			},
			{
				Name:        "arena-meter",
				Every:       time.Second,
				Immediately: true,
				When:        onServer,
				Run: func(ctx context.Context) error {
					return services.From(ctx).Arena.Measure()
				},
			},
			{
				// Its own tick, so a slow database never holds up the war's step.
				Name:        "battles-save",
				Every:       time.Second,
				Immediately: true,
				When:        onServer,
				Run: func(ctx context.Context) error {
					app := services.From(ctx)

					return app.Battles.Save(ctx, app.Arena)
				},
			},
			{
				Name:  "arena-link",
				Every: time.Second,
				When:  onServer,
				Run: func(ctx context.Context) error {
					app := services.From(ctx)
					app.Arena.Redial(ctx, app.PeerURL, app.LinkSecret)

					return nil
				},
			},
		},

		Commands: commands.All,
		Services: laravel.BuildServices(services.New),
	}
}

func onServer(host laravel.Host) bool {
	return host.IsServer()
}
