package troops

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"go.laravel.com/web"

	"app/arena"
	"app/handlers/stats"
	"app/services"
)

// Added is the troop a viewer just added.
type Added struct {
	ID      uint32        `json:"id"`
	Tag     string        `json:"tag"`
	Faction arena.Faction `json:"faction"`
	X       float64       `json:"x"`
	Y       float64       `json:"y"`
}

// Store adds a Gopher for the viewer: one a second per IP address, while Gopherz is under its cap.
// Only the client's pages, or callers sending no Origin, may add troops.
func Store(r *web.Request) *web.Response {
	app := services.From(r.Context())
	origin := stats.Origin(app.ClientURL)
	if sent := r.Header.Get("Origin"); sent != "" && sent != origin {
		return web.Text("").WithStatus(http.StatusForbidden)
	}

	troop, err := app.Arena.Reinforce(r.IP())
	var wait *arena.WaitError
	var response *web.Response
	switch {
	case errors.As(err, &wait):
		response = web.JSON(map[string]any{
			"message":          "one troop a second, try again shortly",
			"retryAfterMillis": (wait.RetryAfter + time.Millisecond - 1).Milliseconds(),
		}).WithStatus(http.StatusTooManyRequests)
	case errors.Is(err, arena.ErrFull):
		response = web.JSON(map[string]any{
			"message": fmt.Sprintf("Gopherz is at its cap of %d troops", app.Arena.MaxTroops()),
		}).WithStatus(http.StatusConflict)
	default:
		response = web.JSON(Added{
			ID: troop.ID, Tag: arena.Tag(arena.FactionGopherz, troop.Adjective, troop.Noun),
			Faction: arena.FactionGopherz, X: troop.X, Y: troop.Y,
		}).WithStatus(http.StatusCreated)
	}

	return response.
		WithHeader("Access-Control-Allow-Origin", origin).
		WithHeader("Cache-Control", "no-store")
}
