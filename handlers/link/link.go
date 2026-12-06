package link

import (
	"context"
	"crypto/subtle"
	"log/slog"
	"net/http"

	"github.com/coder/websocket"
	"go.laravel.com/web"

	"app/services"
)

// Show runs the arena link for the Crustaceanz server when it presents the shared secret.
func Show(r *web.Request) *web.Response {
	world := services.From(r.Context()).Arena

	return accept(r, func(ctx context.Context, conn *websocket.Conn) {
		if err := world.Attach(ctx, conn); err != nil {
			slog.InfoContext(r, "Arena link closed.", "error", err)
		}
	})
}

// Probe echoes every message back so link:probe can time the link without replacing the live session.
func Probe(r *web.Request) *web.Response {
	return accept(r, echo)
}

func accept(r *web.Request, serve func(context.Context, *websocket.Conn)) *web.Response {
	if !isPeer(r) {
		return web.Abort(http.StatusUnauthorized)
	}

	return web.WrapHandler(http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
		conn, err := websocket.Accept(w, hr, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()

		serve(hr.Context(), conn)
	}))(r)
}

func echo(ctx context.Context, conn *websocket.Conn) {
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

func isPeer(r *web.Request) bool {
	secret := services.From(r.Context()).LinkSecret
	token := r.BearerToken()

	return secret != "" && subtle.ConstantTimeCompare([]byte(token), []byte(secret)) == 1
}
