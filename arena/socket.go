package arena

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	maxMessageBytes = 512
	// A socket's message budget is a bucket of messageBurst messages that refills at
	// messagesPerSecond, well above the client's 40 inputs a second. The burst lets through about 5 s of
	// input that queued up behind a stalled connection, while a flood empties it.
	messagesPerSecond = 60
	messageBurst      = 200
	joinTimeout       = 5 * time.Second
	writeTimeout      = 5 * time.Second
)

// errBadMessage ends a connection that broke the protocol.
var errBadMessage = errors.New("arena: the client broke the protocol")

// sockets counts the open sockets of each IP address.
type sockets struct {
	mu        sync.Mutex
	byAddress map[string]int
}

// Admit reserves one of address's sockets, so one visitor can't fill the arena alone. It reports
// false when the address already holds its share; otherwise call release once the socket closes.
func (a *Arena) Admit(address string) (release func(), ok bool) {
	a.sockets.mu.Lock()
	defer a.sockets.mu.Unlock()

	if a.sockets.byAddress[address] >= a.config.MaxPerAddress {
		return nil, false
	}
	a.sockets.byAddress[address]++

	return sync.OnceFunc(func() {
		a.sockets.mu.Lock()
		defer a.sockets.mu.Unlock()

		if a.sockets.byAddress[address]--; a.sockets.byAddress[address] == 0 {
			delete(a.sockets.byAddress, address)
		}
	}), true
}

// Serve plays one browser's game over conn until it disconnects. The calling goroutine reads the
// player's input while the player's own goroutine sends a frame after every step and is the
// socket's only writer.
func (a *Arena) Serve(ctx context.Context, conn *websocket.Conn) error {
	conn.SetReadLimit(maxMessageBytes)

	join, err := readJoin(ctx, conn)
	if err != nil {
		return err
	}

	p, err := a.Join(join.Name)
	if errors.Is(err, ErrFull) {
		return conn.Close(websocket.StatusTryAgainLater, "the arena is full, try again soon")
	}
	if errors.Is(err, ErrNoName) {
		return conn.Close(websocket.StatusPolicyViolation, "pick a name to play")
	}
	if err != nil {
		return err
	}
	defer a.Leave(p)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go a.stream(ctx, conn, p)

	return a.listen(conn, p)
}

func readJoin(ctx context.Context, conn *websocket.Conn) (Join, error) {
	// An expired read context would drop the socket without a reason, so a timer closes it with one.
	late := time.AfterFunc(joinTimeout, func() {
		_ = conn.Close(websocket.StatusPolicyViolation, "send join within 5 seconds")
	})
	defer late.Stop()

	var join Join
	kind, data, err := conn.Read(ctx)
	if err != nil {
		return join, err
	}
	if kind != websocket.MessageText || json.Unmarshal(data, &join) != nil || join.Type != "join" {
		return join, errors.Join(errBadMessage, conn.Close(websocket.StatusPolicyViolation, "join first"))
	}

	return join, nil
}

// budget is a player socket's message budget, as messageBurst describes.
type budget struct {
	left   float64
	filled time.Time
}

func newBudget(now time.Time) budget {
	return budget{left: messageBurst, filled: now}
}

// spend spends one message at now, refilling first for the time since the last one. It reports false,
// spending nothing, when the budget is empty.
func (b *budget) spend(now time.Time) bool {
	b.left = min(messageBurst, b.left+now.Sub(b.filled).Seconds()*messagesPerSecond)
	b.filled = now
	if b.left < 1 {
		return false
	}
	b.left--

	return true
}

// listen applies the player's input until the socket closes. Its reads carry no context, because
// the stream closes the socket when the player leaves.
func (a *Arena) listen(conn *websocket.Conn, p *Fighter) error {
	budget := newBudget(time.Now())
	for {
		kind, data, err := conn.Read(context.Background())
		if err != nil {
			return err
		}
		if !budget.spend(time.Now()) {
			return errors.Join(errBadMessage, conn.Close(websocket.StatusPolicyViolation, "slow down"))
		}
		if kind != websocket.MessageBinary {
			var ping Ping
			if json.Unmarshal(data, &ping) == nil && ping.Type == "ping" {
				p.pongDue.Store(true)
			}

			continue
		}
		input, err := DecodeInput(data)
		if err != nil {
			return errors.Join(errBadMessage, conn.Close(websocket.StatusUnsupportedData, "malformed input"))
		}
		p.SetInput(input)
	}
}

// stream is the player's goroutine: after every step it sends the player's frame, and once a
// second the meter and scores. A slow browser misses frames instead of holding up the tick, and one
// that stops reading for writeTimeout loses its socket.
func (a *Arena) stream(ctx context.Context, conn *websocket.Conn, p *Fighter) {
	defer func() { _ = conn.CloseNow() }()

	s := socket{conn: conn, deadline: time.AfterFunc(writeTimeout, func() { _ = conn.CloseNow() })}
	s.deadline.Stop()
	defer s.deadline.Stop()

	welcome := Welcome{Type: "welcome", Protocol: ProtocolVersion, ID: p.ID, Faction: FactionGopherz, Name: p.Name}
	if a.writeJSON(s, welcome) != nil {
		return
	}

	meterTicker := time.NewTicker(time.Second)
	defer meterTicker.Stop()

	var frame []byte
	wasAlive := true
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.done:
			return
		case <-meterTicker.C:
			for _, message := range a.meterMessages() {
				if a.write(s, websocket.MessageText, message) != nil {
					return
				}
			}
		case <-p.wake:
			a.mu.RLock()
			view := a.view(p)
			alive := p.alive
			death := Death{Type: "death", Killer: p.killer, KillerFaction: p.killerFaction}
			a.mu.RUnlock()

			frame = AppendFrame(frame[:0], &view)
			if a.write(s, websocket.MessageBinary, frame) != nil {
				return
			}
			if p.pongDue.Swap(false) && a.write(s, websocket.MessageText, pongMessage) != nil {
				return
			}
			if wasAlive && !alive && a.writeJSON(s, death) != nil {
				return
			}
			wasAlive = alive
		}
	}
}

// socket is the stream's side of a connection: a write that stalls past writeTimeout trips
// deadline, which closes the connection.
type socket struct {
	conn     *websocket.Conn
	deadline *time.Timer
}

func (a *Arena) writeJSON(s socket, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}

	return a.write(s, websocket.MessageText, data)
}

// write sends one message and counts its bytes for the meter.
func (a *Arena) write(s socket, kind websocket.MessageType, data []byte) error {
	s.deadline.Reset(writeTimeout)
	defer s.deadline.Stop()

	if err := s.conn.Write(context.Background(), kind, data); err != nil {
		return err
	}
	a.meter.bytes.Add(int64(len(data)))

	return nil
}
