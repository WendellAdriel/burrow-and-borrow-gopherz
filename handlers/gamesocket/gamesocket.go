package gamesocket

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/coder/websocket"
	"go.laravel.com/web"

	"app/arena"
	"app/services"
)

// Show upgrades the request to a WebSocket and streams the battle on it. Each IP address may hold
// only a few sockets at once.
func Show(r *web.Request) *web.Response {
	app := services.From(r.Context())
	clientURL, world := app.ClientURL, app.Arena

	return web.WrapHandler(http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
		conn, err := websocket.Accept(w, hr, &websocket.AcceptOptions{OriginPatterns: originPatterns(clientURL)})
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()

		// Browsers hide a refused handshake's reason, so a refused viewer is accepted and then told why.
		release, err := world.Admit(r.IP())
		if errors.Is(err, arena.ErrTooManyViewers) {
			_ = conn.Close(websocket.StatusTryAgainLater, "The battle has all the viewers it can take. Try again soon.")

			return
		}
		if err != nil {
			slog.WarnContext(r, "Socket refused: the address holds too many sockets.", "ip", r.IP())
			_ = conn.Close(websocket.StatusTryAgainLater, "Too many battles are open from your network. Close one and try again.")

			return
		}
		defer release()

		slog.InfoContext(r, "Viewer socket opened.", "ip", r.IP())
		_ = world.Serve(hr.Context(), conn)
	}))(r)
}

// originPatterns lets the client's pages open sockets here; browsers on other origins are refused.
func originPatterns(clientURL string) []string {
	parsed, err := url.Parse(clientURL)
	if err != nil || parsed.Host == "" {
		return nil
	}

	return []string{parsed.Host}
}
