package stats

import (
	"net/url"

	"go.laravel.com/web"

	"app/services"
)

// Show returns the shared arena's scores and meters so the client's landing page can show both factions.
func Show(r *web.Request) *web.Response {
	app := services.From(r.Context())

	return web.JSON(app.Arena.Stats()).
		WithHeader("Access-Control-Allow-Origin", Origin(app.ClientURL)).
		WithHeader("Cache-Control", "no-store")
}

// Origin trims the client's URL to the scheme and host a browser sends as its origin.
func Origin(clientURL string) string {
	parsed, err := url.Parse(clientURL)
	if err != nil || parsed.Host == "" {
		return ""
	}

	return parsed.Scheme + "://" + parsed.Host
}
