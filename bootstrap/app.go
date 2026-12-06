package bootstrap

import (
	laravel "go.laravel.com"

	"app/routes"
	"app/services"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			Bare:   routes.Game,
			Health: "/up",
		},

		Services: laravel.BuildServices(services.New),
	}
}
