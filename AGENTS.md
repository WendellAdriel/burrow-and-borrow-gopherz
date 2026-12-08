# Laravel for Go Application

This is the Gopherz game server for Burrow & Borrow, a Laravel for Go application with no frontend. The Burrow & Borrow client (`WendellAdriel/burrow-and-borrow`) hosts the watch page and the history, and connects here over WebSockets. This server links to the Crustaceanz server (`WendellAdriel/burrow-and-borrow-crustaceanz`) so both factions fight on one battlefield.

## Project Layout

- `bootstrap/app.go` — Application options (`bootstrap.Options()`): routes and services.
- `routes/web.go` — The bare routes: `/` redirects to the client, `/ws` serves viewers, `/link` serves the Crustaceanz server, `/troops` adds gophers, `/stats` and `/battles` serve the battle and its history.
- `handlers/` — Request handler packages organized by resource.
- `services/` — Application services built in `services.New` and accessed via `services.From(ctx)`.
- `tests/feature/` — Feature tests using `tests.New(t)`, and WebSocket tests against `tests.Server(t, overrides)`.

## Game rules

- The rules live in `protocol/PROTOCOL.md` and both servers implement them. A rule change lands in the client's `protocol/`, then in both engines with mirrored tests (`arena/*_test.go` in Gopherz, `src/arena/tests.rs` in Crustaceanz), so the two servers never disagree.
- The five maps in `protocol/maps/` come from the client's `scripts/generate-map.mjs`. Regenerate them with `make map` there rather than editing them.

## Commands

- Run every check CI runs: `make check` (golangci-lint fmt and run, gohawk, `go mod verify`, tests, govulncheck); `make test-race` runs the tests with the race detector
- Run tests: `go test ./...` (filter by name, e.g. `go test ./tests/feature -run Link`)

## Conventions

- Check the installed framework docs first. Never guess Laravel for Go APIs from Laravel PHP or other Go frameworks—use the `writing-laravel-go-apps` skill to locate and read the exact Markdown docs for the installed `go.laravel.com` version.
- Check sibling files before adding new code and match the application's existing patterns. Be disciplined about creating new folders—organize cleanly by domain, keep a model's authorization policy alongside the model (or in `policies/` if the project uses one), and group small sets of events or listeners together rather than splitting every type into its own file.
- Keep handlers lean and resource-oriented, using standard CRUD actions (`Index`, `Show`, `Create`, `Store`, `Edit`, `Update`, `Destroy`). When an operation doesn't fit those verbs, create a focused sub-resource handler package rather than adding custom verb functions to an existing resource.
- Write expressive, direct, idiomatic Go. Favor clear domain names, short cohesive functions, and shallow structure over layers of indirection (no speculative repositories or abstract wrappers). Use comments sparingly—only for a non-obvious *why*, never to narrate what the code does.
- Keep tests straightforward and focused on app behavior. Write HTTP feature tests (`client.Get`, `client.Post`, etc.) with subsystem fakes (`queuetest.New`, `mailtest.New`, etc.), and test jobs, listeners, and scheduled logic directly in their own test files. Verify changes with real tests rather than throwaway scripts, and do not test framework behavior itself.

## Skills

Load the relevant skill under `.agents/skills/` when working on these areas:

- `writing-laravel-go-apps` — Locating version-matched framework docs, application structure, resource handlers, action functions, and Go style.
- `testing-laravel-go-apps` — Writing feature tests, database/factory/seeder setup, faking subsystems, and testing jobs and scheduled code directly.
- `upgrading-laravel-go` — Upgrading `go.laravel.com` to the latest release and applying applicable changes from the bundled `docs/upgrade.md`.
