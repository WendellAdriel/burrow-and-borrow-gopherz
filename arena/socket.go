package arena

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

const (
	maxMessageBytes = 512
	// A socket's message budget is a bucket of messageBurst messages that refills at
	// messagesPerSecond, well above the client's 10 views a second.
	messagesPerSecond = 60
	messageBurst      = 200
	writeTimeout      = 5 * time.Second
	// frameRate is how many frames a second a viewer gets; the battlefield steps at TickRate.
	frameRate = 10
	// viewMargin widens a view so troops walking in are already there.
	viewMargin = 200.0
	maxViewW   = 4000.0
	maxViewH   = 2500.0
	startViewW = 1600.0
	startViewH = 900.0
)

// ErrTooManyViewers is returned by Admit when the server already holds its maximum of viewers.
var ErrTooManyViewers = errors.New("arena: too many viewers")

// errBadMessage ends a connection that broke the protocol.
var errBadMessage = errors.New("arena: the viewer broke the protocol")

// sockets counts the open viewer sockets, in all and per IP address.
type sockets struct {
	mu        sync.Mutex
	total     int
	byAddress map[string]int
}

// Admit reserves a viewer socket for address. It fails when the address already holds its share
// or the server is full; otherwise call release once the socket closes.
func (a *Arena) Admit(address string) (release func(), err error) {
	a.sockets.mu.Lock()
	defer a.sockets.mu.Unlock()

	if a.sockets.byAddress[address] >= a.config.MaxPerAddress {
		return nil, ErrFull
	}
	if a.sockets.total >= a.config.MaxViewers {
		return nil, ErrTooManyViewers
	}
	a.sockets.byAddress[address]++
	a.sockets.total++

	return sync.OnceFunc(func() {
		a.sockets.mu.Lock()
		defer a.sockets.mu.Unlock()

		a.sockets.total--
		if a.sockets.byAddress[address]--; a.sockets.byAddress[address] == 0 {
			delete(a.sockets.byAddress, address)
		}
	}), nil
}

// viewer is one open watch page. Its stream goroutine sends frames when the step wakes it.
type viewer struct {
	view atomic.Pointer[View]
	wake chan struct{}
}

func (v *viewer) wakeUp() {
	select {
	case v.wake <- struct{}{}:
	default:
	}
}

// Viewers counts the watch pages open on this server.
func (a *Arena) Viewers() int {
	a.mu.RLock()
	defer a.mu.RUnlock()

	return len(a.viewers)
}

// Serve streams the battle to one watch page until it disconnects. The calling goroutine reads
// the viewer's `view` messages while the stream goroutine is the socket's only writer.
func (a *Arena) Serve(ctx context.Context, conn *websocket.Conn) error {
	conn.SetReadLimit(maxMessageBytes)

	v := &viewer{wake: make(chan struct{}, 1)}
	a.mu.Lock()
	v.view.Store(&View{X: a.world.Width/2 - startViewW/2, Y: a.world.Height/2 - startViewH/2, W: startViewW, H: startViewH})
	a.viewers[v] = struct{}{}
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.viewers, v)
		a.mu.Unlock()
	}()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go a.stream(ctx, conn, v)

	return a.listen(conn, v)
}

// budget is a viewer socket's message budget, as messageBurst describes.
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

// listen applies the viewer's `view` messages until the socket closes. Its reads carry no context,
// because the stream closes the socket when it stops.
func (a *Arena) listen(conn *websocket.Conn, v *viewer) error {
	budget := newBudget(time.Now())
	for {
		kind, data, err := conn.Read(context.Background())
		if err != nil {
			return err
		}
		if !budget.spend(time.Now()) {
			return errors.Join(errBadMessage, conn.Close(websocket.StatusPolicyViolation, "slow down"))
		}
		var view View
		if kind != websocket.MessageText || json.Unmarshal(data, &view) != nil || view.Type != "view" {
			continue
		}
		v.view.Store(&view)
	}
}

// stream is the viewer's goroutine: it sends a frame whenever the step wakes it, and once a second
// the minimap and the battle. A slow browser misses frames instead of holding up the step, and one
// that stops reading for writeTimeout loses its socket.
func (a *Arena) stream(ctx context.Context, conn *websocket.Conn, v *viewer) {
	defer func() { _ = conn.CloseNow() }()

	s := socket{conn: conn, deadline: time.AfterFunc(writeTimeout, func() { _ = conn.CloseNow() })}
	s.deadline.Stop()
	defer s.deadline.Stop()

	// The step swaps the map at the hour, so the arena's name is read under the lock.
	a.mu.RLock()
	name := a.world.Arena
	a.mu.RUnlock()
	if a.writeJSON(s, Welcome{Type: "welcome", Protocol: ProtocolVersion, Server: FactionGopherz, Arena: name}) != nil {
		return
	}

	summary := time.NewTicker(time.Second)
	defer summary.Stop()

	var frame []byte
	for {
		select {
		case <-ctx.Done():
			return
		case <-summary.C:
			for _, message := range a.summary() {
				if a.write(s, message.kind, message.data) != nil {
					return
				}
			}
		case <-v.wake:
			a.mu.RLock()
			view := a.view(*v.view.Load())
			a.mu.RUnlock()

			frame = AppendFrame(frame[:0], &view)
			if a.write(s, websocket.MessageBinary, frame) != nil {
				return
			}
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
