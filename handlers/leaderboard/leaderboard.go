package leaderboard

import (
	"go.laravel.com/web"

	"app/handlers/stats"
	"app/services"
)

// Index returns the hall of fame for the client's landing page.
func Index(r *web.Request) *web.Response {
	app := services.From(r.Context())

	return web.JSON(map[string]any{"top": app.Leaderboard.Top(r.Context())}).
		WithHeader("Access-Control-Allow-Origin", stats.Origin(app.ClientURL)).
		WithHeader("Cache-Control", "no-store")
}
