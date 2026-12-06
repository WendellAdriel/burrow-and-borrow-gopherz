package commands

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/coder/websocket"
	"go.laravel.com/console"

	"app/services"
)

// maxPingSize stays under the 32 KiB read limit coder/websocket applies to every connection.
const maxPingSize = 32 << 10

// LinkProbe measures the round trip to the Crustaceanz server over the same link the arena uses.
type LinkProbe struct {
	peer  string
	pings int
	size  int
}

func (*LinkProbe) Name() string { return "link:probe" }
func (*LinkProbe) Description() string {
	return "Measure the round trip to the Crustaceanz server's link"
}

func (p *LinkProbe) Flags(flags *flag.FlagSet) {
	flags.StringVar(&p.peer, "peer", "", "The peer's probe `URL`; defaults to PEER_URL/probe")
	flags.IntVar(&p.pings, "pings", 50, "How many `pings` to send")
	flags.IntVar(&p.size, "size", 2048, "Bytes in each ping, about one tick of arena state")
}

func (p *LinkProbe) Run(ctx context.Context, c *console.Console) error {
	app := services.From(ctx)
	peer := p.peer
	if peer == "" && app.PeerURL != "" {
		peer = app.PeerURL + "/probe"
	}
	if peer == "" || p.pings < 1 {
		return errors.New("set --peer or PEER_URL, and send at least one ping")
	}
	if p.size < 1 || p.size > maxPingSize {
		return fmt.Errorf("--size must be between 1 and %d bytes", maxPingSize)
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, peer, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer " + app.LinkSecret}},
	})
	if err != nil {
		return fmt.Errorf("dial %s: %w", peer, err)
	}
	defer func() { _ = conn.CloseNow() }()

	rtts, err := ping(ctx, conn, p.pings, p.size)
	if err != nil {
		return err
	}

	slices.Sort(rtts)
	c.Linef("%d pings of %d bytes to %s", len(rtts), p.size, peer)
	c.Linef("min %s · median %s · p95 %s · max %s",
		rtts[0], rtts[len(rtts)/2], rtts[len(rtts)*95/100], rtts[len(rtts)-1])

	return nil
}

func ping(ctx context.Context, conn *websocket.Conn, pings, size int) ([]time.Duration, error) {
	payload := make([]byte, size)
	_, _ = rand.Read(payload)
	rtts := make([]time.Duration, 0, pings)

	for range pings {
		start := time.Now()
		if err := conn.Write(ctx, websocket.MessageBinary, payload); err != nil {
			return nil, err
		}
		if _, _, err := conn.Read(ctx); err != nil {
			return nil, err
		}
		rtts = append(rtts, time.Since(start).Round(10*time.Microsecond))
	}

	return rtts, nil
}
