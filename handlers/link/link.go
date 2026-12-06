package link

import (
	"crypto/subtle"
	"net/http"

	"github.com/coder/websocket"
	"go.laravel.com/web"

	"app/handlers/gamesocket"
	"app/services"
)

// Show accepts the Crustaceanz server's link when it presents the shared secret.
func Show(r *web.Request) *web.Response {
	if !isPeer(r) {
		return web.Abort(http.StatusUnauthorized)
	}

	return web.WrapHandler(http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
		conn, err := websocket.Accept(w, hr, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()

		gamesocket.Echo(hr.Context(), conn)
	}))(r)
}

func isPeer(r *web.Request) bool {
	secret := services.From(r.Context()).LinkSecret
	token := r.BearerToken()

	return secret != "" && subtle.ConstantTimeCompare([]byte(token), []byte(secret)) == 1
}
