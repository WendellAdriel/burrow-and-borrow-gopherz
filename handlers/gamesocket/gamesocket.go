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

// Show upgrades the request to a WebSocket and echoes every message back.
func Show(r *web.Request) *web.Response {
	clientURL := services.From(r.Context()).ClientURL

	return web.WrapHandler(http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
		conn, err := websocket.Accept(w, hr, &websocket.AcceptOptions{OriginPatterns: originPatterns(clientURL)})
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()

		slog.InfoContext(r, "Game socket opened.", "ip", r.IP())
		Echo(hr.Context(), conn)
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

// Echo writes every message it reads back to the same connection until the peer leaves.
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
