package routes

import (
	"net/http"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/battles"
	"app/handlers/gamesocket"
	"app/handlers/home"
	"app/handlers/link"
	"app/handlers/stats"
	"app/handlers/troops"
)

func Game(route *routing.Router, cfg *config.Config) {
	route.Get("/", home.Show)
	// Sockets outlive any request timeout, and a timeout makes the framework flush the hijacked connection...
	route.Get("/ws", gamesocket.Show).Timeout(0)
	route.Get("/link", link.Show).Timeout(0)
	route.Get("/link/probe", link.Probe).Timeout(0)
	route.Get("/stats", stats.Show)
	route.Post("/troops", troops.Store)
	route.Get("/battles", battles.Index)
	route.Get("/battles/{battle}", battles.Show)

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
