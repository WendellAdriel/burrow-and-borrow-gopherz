package gamesocket

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/coder/websocket"
	"go.laravel.com/web"

	"app/services"
)

// Show upgrades the request to a WebSocket and plays the visitor's game on it. Each IP address may
// hold only a few sockets at once.
func Show(r *web.Request) *web.Response {
	app := services.From(r.Context())
	clientURL, world := app.ClientURL, app.Arena

	return web.WrapHandler(http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
		conn, err := websocket.Accept(w, hr, &websocket.AcceptOptions{OriginPatterns: originPatterns(clientURL)})
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()

		// Browsers hide a refused handshake's reason, so a refused visitor is accepted and then told why.
		release, ok := world.Admit(r.IP())
		if !ok {
			slog.WarnContext(r, "Socket refused: the address holds too many games.", "ip", r.IP())
			_ = conn.Close(websocket.StatusTryAgainLater, "Too many games are open from your network. Close one and try again.")

			return
		}
		defer release()

		slog.InfoContext(r, "Game socket opened.", "ip", r.IP())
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

// Echo serves the link until Phase 4 replaces it. It writes every message it reads back to the same connection until the peer leaves.
func Echo(ctx context.Context, conn *websocket.Conn) {
	for {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		if err := conn.Write(ctx, kind, data); err != nil {
			return
		}
	}
}
