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
	// Sockets outlive any request timeout, and a timeout makes the framework flush the hijacked connection...
	route.Get("/ws", gamesocket.Show).Timeout(0)
	route.Get("/link", link.Show).Timeout(0)

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
