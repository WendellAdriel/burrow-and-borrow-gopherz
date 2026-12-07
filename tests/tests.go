package tests

import (
	"log/slog"
	"maps"
	"net/http/httptest"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
	"go.laravel.com/web"

	"app/bootstrap"
)

const (
	ClientURL  = "https://burrow-and-borrow.test"
	LinkSecret = "test-link-secret"
)

var env = map[string]string{
	"APP_NAME":          "Burrow & Borrow Gopherz",
	"APP_ENV":           "testing",
	"APP_DEBUG":         "true",
	"CACHE_STORE":       "memory",
	"OTEL_SDK_DISABLED": "true",
	"QUEUE_CONNECTION":  "sync",
	"SESSION_DRIVER":    "memory",
	"CLIENT_URL":        ClientURL,
	"ARENA_LINK_SECRET": LinkSecret,
}

func New(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	with = append([]laraveltest.Option{laraveltest.Env(env)}, with...)

	return laraveltest.New(t, Options(), with...)
}

// Server runs the application on a real listener, for clients such as
// WebSockets that need a connection the test client can't provide.
func Server(t testing.TB, overrides map[string]string) (*httptest.Server, *laravel.App) {
	t.Helper()

	vars := maps.Clone(env)
	maps.Copy(vars, overrides)
	vars["APP_KEY"] = crypt.GenerateKey(crypt.AES256CBC)

	options := Options()
	options.Logger = slog.New(web.LogHandler(slog.NewTextHandler(t.Output(), nil)))
	options.Env = config.NewEnv(vars)
	options.Config = config.FromEnv(options.Env)

	app, err := laravel.New(options)
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(app)
	t.Cleanup(func() {
		server.Close()
		_ = app.Close()
	})

	return server, app
}

// Options are the application's options with SQLite added, so database tests need no server.
func Options() laravel.Options {
	options := bootstrap.Options()
	options.Drivers = append(options.Drivers, sqlite.Driver)

	return options
}
