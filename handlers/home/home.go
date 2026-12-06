package home

import (
	"go.laravel.com/web"

	"app/services"
)

// Show sends visitors to the client, which hosts the landing page and the game.
func Show(r *web.Request) *web.Response {
	return web.Redirect(services.From(r.Context()).ClientURL)
}
