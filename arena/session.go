package arena

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	helloTimeout    = 5 * time.Second
	pingInterval    = time.Second
	linkBacklog     = 64
	maxLinkMessage  = 1 << 20
	firstBackoff    = time.Second
	maxBackoff      = 10 * time.Second
	stableSession   = 10 * time.Second
	linkDialTimeout = 10 * time.Second
)

var errLinkRefused = errors.New("arena: the peer broke the link protocol")

type outgoing struct {
	kind websocket.MessageType
	data []byte
}

// session is one open link. The step hands it ticks without waiting; a peer that falls
// linkBacklog messages behind loses the link.
type session struct {
	out    chan outgoing
	done   chan struct{}
	closed sync.Once
}

func newSession() *session {
	return &session{out: make(chan outgoing, linkBacklog), done: make(chan struct{})}
}

func (s *session) close() {
	s.closed.Do(func() { close(s.done) })
}

// send queues a message, closing the session when the peer is too far behind.
func (s *session) send(kind websocket.MessageType, data []byte) {
	select {
	case s.out <- outgoing{kind, data}:
	default:
		s.close()
	}
}

// Attach runs a link session over conn until either side drops it. Both the dialer and the
// /link handler call it.
func (a *Arena) Attach(ctx context.Context, conn *websocket.Conn) error {
	conn.SetReadLimit(maxLinkMessage)

	hello, err := json.Marshal(Hello{Type: "hello", Protocol: ProtocolVersion, Faction: FactionGopherz})
	if err != nil {
		return err
	}
	if err := conn.Write(ctx, websocket.MessageText, hello); err != nil {
		return err
	}
	if err := readHello(ctx, conn); err != nil {
		return err
	}

	s := newSession()
	a.mu.Lock()
	a.open(s)
	a.mu.Unlock()
	defer func() {
		s.close()
		a.mu.Lock()
		a.drop(s)
		a.mu.Unlock()
	}()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go a.relay(ctx, conn, s)
	go func() {
		<-s.done
		cancel()
		_ = conn.CloseNow()
	}()

	return a.read(ctx, conn, s)
}

func readHello(ctx context.Context, conn *websocket.Conn) error {
	late := time.AfterFunc(helloTimeout, func() {
		_ = conn.Close(websocket.StatusPolicyViolation, "send hello within 5 seconds")
	})
	defer late.Stop()

	kind, data, err := conn.Read(ctx)
	if err != nil {
		return err
	}
	var hello Hello
	if kind != websocket.MessageText || json.Unmarshal(data, &hello) != nil || hello.Type != "hello" ||
		hello.Protocol != ProtocolVersion || hello.Faction != FactionCrustaceanz {
		return errors.Join(errLinkRefused, conn.Close(websocket.StatusPolicyViolation, "hello from Crustaceanz first"))
	}

	return nil
}

// relay writes queued messages and pings the peer once a second to time the link.
func (a *Arena) relay(ctx context.Context, conn *websocket.Conn, s *session) {
	defer s.close()

	pings := time.NewTicker(pingInterval)
	defer pings.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case message := <-s.out:
			writeCtx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := conn.Write(writeCtx, message.kind, message.data)
			cancel()
			if err != nil {
				return
			}
		case <-pings.C:
			go a.ping(ctx, conn, s)
		}
	}
}

func (a *Arena) ping(ctx context.Context, conn *websocket.Conn, s *session) {
	ctx, cancel := context.WithTimeout(ctx, pingInterval)
	defer cancel()

	started := time.Now()
	if conn.Ping(ctx) != nil {
		return
	}
	a.mu.Lock()
	if a.peer.session == s {
		a.peer.rttMillis = float64(time.Since(started).Microseconds()) / 1000
	}
	a.mu.Unlock()
}

// read applies the peer's messages until the link drops. A session that was replaced or fell
// behind stops without touching the next one's state.
func (a *Arena) read(ctx context.Context, conn *websocket.Conn, s *session) error {
	for {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			return err
		}

		var apply func()
		if kind == websocket.MessageBinary {
			tick, err := DecodeLinkTick(data)
			if err != nil {
				return errors.Join(err, conn.Close(websocket.StatusUnsupportedData, "malformed tick"))
			}
			apply = func() { a.receive(tick) }
		} else {
			apply = a.textMessage(data)
		}

		a.mu.Lock()
		current := a.peer.session == s
		if current && apply != nil {
			apply()
		}
		a.mu.Unlock()
		if !current {
			return nil
		}
	}
}

// textMessage decodes the peer's scores or meter into the change it makes, or nil for anything else.
func (a *Arena) textMessage(data []byte) func() {
	var header struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(data, &header) != nil {
		return nil
	}

	switch header.Type {
	case "scores":
		var scores LinkScores
		if json.Unmarshal(data, &scores) == nil {
			return func() { a.peer.scores = scores.Players }
		}
	case "meter":
		var meter LinkMeter
		if json.Unmarshal(data, &meter) == nil {
			return func() { a.peer.meter = &meter.Meter }
		}
	}

	return nil
}

// dialer remembers when the next dial may start, so a down peer is retried with backoff.
type dialer struct {
	busy    bool
	next    time.Time
	backoff time.Duration
}

// Redial starts dialing the peer in the background when no link is up and the backoff allows it.
// A tick calls it once a second.
func (a *Arena) Redial(ctx context.Context, url, secret string) {
	a.mu.Lock()
	if url == "" || a.linked() || a.dialer.busy || time.Now().Before(a.dialer.next) {
		a.mu.Unlock()

		return
	}
	a.dialer.busy = true
	a.mu.Unlock()

	go func() {
		started := time.Now()
		if err := a.dial(context.WithoutCancel(ctx), url, secret); err != nil {
			slog.InfoContext(ctx, "Arena link closed.", "error", err)
		}

		a.mu.Lock()
		defer a.mu.Unlock()
		lasted := a.peer.openedAt.After(started) && time.Since(a.peer.openedAt) >= stableSession
		if a.dialer.backoff == 0 || lasted {
			a.dialer.backoff = firstBackoff
		}
		a.dialer.busy = false
		a.dialer.next = time.Now().Add(a.dialer.backoff)
		a.dialer.backoff = min(2*a.dialer.backoff, maxBackoff)
	}()
}

func (a *Arena) dial(ctx context.Context, url, secret string) error {
	dialCtx, cancel := context.WithTimeout(ctx, linkDialTimeout)
	conn, _, err := websocket.Dial(dialCtx, url, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer " + secret}},
	})
	cancel()
	if err != nil {
		return fmt.Errorf("arena: dial %s: %w", url, err)
	}
	defer func() { _ = conn.CloseNow() }()

	return a.Attach(ctx, conn)
}
