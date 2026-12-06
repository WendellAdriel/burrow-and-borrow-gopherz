package bootstrap

import (
	laravel "go.laravel.com"

	"app/commands"
	"app/routes"
	"app/services"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			Bare:   routes.Game,
			Health: "/up",
		},

		Commands: commands.All,
		Services: laravel.BuildServices(services.New),
	}
}
