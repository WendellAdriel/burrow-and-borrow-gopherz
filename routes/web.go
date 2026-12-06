package routes

import (
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/gamesocket"
	"app/handlers/home"
	"app/handlers/link"
)

func Game(route *routing.Router, cfg *config.Config) {
	route.Get("/", home.Show)
	route.Get("/ws", gamesocket.Show)
	route.Get("/link", link.Show)

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
