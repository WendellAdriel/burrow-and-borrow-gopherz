<p align="center"><img src="public/icon.png" width="128" alt="Gopherz icon"></p>

# Burrow & Borrow: Gopherz

The Gopherz server of [Burrow & Borrow](https://github.com/WendellAdriel/burrow-and-borrow), a Go vs Rust arena shooter. This [Laravel for Go](https://laravel.com/go) app runs every gopher, human or bot. Its peer, [burrow-and-borrow-crustaceanz](https://github.com/WendellAdriel/burrow-and-borrow-crustaceanz), runs the crabs on Laravel for Rust, and both share one arena.

Play it at **https://burrow-and-borrow.laravel.cloud**. Opening this server's own URL redirects there.

## How it works

- **A server tick is the game loop.** A Laravel `Tick` named `arena-step` runs 20 times a second inside the web server process. It moves every gopher and bullet, applies hits on gophers, and wakes the players. `arena-meter` measures the process once a second, and `arena-link` redials the peer when the link is down.
- **A goroutine per gopher.** Every bot runs its own goroutine that picks a target after each step, then walks and shoots. Every human gets a goroutine that renders that player's view into a binary frame after each step and writes it to the socket. A slow browser misses frames and never holds up the tick.
- **A raw WebSocket on the hot path.** `/ws` hands the connection to [`coder/websocket`](https://github.com/coder/websocket). The first message is a `join`, then the client sends 7-byte input messages and the server sends binary frames.
- **The link.** This server dials `PEER_URL` (the Crustaceanz `/link` socket) with `ARENA_LINK_SECRET` as a bearer token. Each side sends a binary `tick` 20 times a second with its own faction's players and events. Gopherz decides hits on gophers and scores hits by gophers, and owns the even power-up IDs. When the link drops, gophers keep playing against their bots.
- **The protocol.** [`protocol/`](protocol) is a copy of the client repo's protocol folder: the spec, the shared map, and golden vectors that the codecs and the name filter are tested against. Update it with `make protocol-sync` from a sibling checkout of the client repo. Never edit it by hand.
- **Stats.** `/stats` returns both factions' scores and headcounts, both servers' meters, and the link's round trip. `./app link:probe --pings 50` measures the link from a deployed instance.
- **Hall of fame.** This server sees both factions, so it keeps the hall of fame: the 10 best session scores of named players, gophers and crabs alike. `arena-meter` records every named human once a second, `/leaderboard` serves the board to the lobby, and `leaderboard-save` writes changed scores to Postgres every 10 s. Without `DATABASE_URL` the board lives in memory and resets on every deploy.

## Benchmarks

Measured on Laravel Cloud on 2026-12-06. Each server runs as one `flex-512mb` replica, the smallest app instance size Cloud offers. Both are in `us-east-2`, and the link's round trip is about 25 ms.

| Load per server | Runtime | Tasks | RAM (RSS) | CPU | Step | Sent |
| --- | --- | --- | --- | --- | --- | --- |
| 20 bots, no players | Go 1.27 | 35 goroutines | about 23 MB | 1% of one CPU | 105 µs | none |
| 20 bots, no players | Rust 1.100 | 24 Tokio tasks | about 29 MB | 0.5% of one CPU | 40 µs | none |
| 40 players firing and turning | Go 1.27 | 94 goroutines | about 29 MB | 13% of one CPU | 260 µs | about 2.4 MB/s |
| 40 players firing and turning | Rust 1.100 | 44 Tokio tasks | about 34 MB | 8% of one CPU | 100 µs | about 2.4 MB/s |

In the 40-player run, 40 load-test sockets on each server sent input 30 times a second for 65 s, from two addresses. All 80 stayed open to the end, and each got about 19.5 frames a second, averaging about 3 KB each. Step is the mean time of one 20 Hz world step, sampled every 5 s.

## Running locally

You need Go 1.27+. Both servers read the same `ARENA_LINK_SECRET`.

```shell
cp .env.example .env
go build -o app .
./app key:generate
ARENA_LINK_SECRET=dev-secret PEER_URL=ws://127.0.0.1:8102/link ./app serve --port 8101
```

Start the Crustaceanz server on port 8102 with the same secret, then run the client as its README describes.

| Variable | Default | Purpose |
| --- | --- | --- |
| `CLIENT_URL` | `https://burrow-and-borrow.laravel.cloud` | Where `/` redirects, and the origin allowed to open game sockets |
| `PEER_URL` | none | The Crustaceanz link socket. Without it, gophers play only against their bots |
| `ARENA_LINK_SECRET` | none | Shared bearer token for the link |
| `ARENA_BOTS_PER_SIDE` | `20` | The fewest gophers kept in the arena. Each human replaces one bot, and humans on either side can raise it |
| `ARENA_MAX_PLAYERS` | `40` | Most human players connected at once |
| `ARENA_MAX_PER_IP` | `20` | Most games one IP address may have open at once |
| `DATABASE_URL` | none | Postgres for the hall of fame. Without it, the board resets on every deploy. Add `./app migrate --force` to the deploy commands when you attach one |

## Checks

```shell
make check       # format check, golangci-lint, gohawk, go mod verify, tests, govulncheck
make test-race
```

## Deployment

The app runs on [Laravel Cloud](https://cloud.laravel.com) as one `flex-512mb` replica with no autoscaling, because the world lives in that process's memory. Several replicas would each run a separate world. Cloud builds the binary with:

```shell
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o app .
```

## License

Burrow & Borrow is open-source software licensed under the [MIT license](LICENSE.md).
