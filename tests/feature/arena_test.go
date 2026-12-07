package feature_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"app/arena"
	"app/services"
	"app/tests"
)

func TestTheStepTickAdvancesTheArena(t *testing.T) {
	client := tests.New(t)

	if err := client.Tick("arena-step"); err != nil {
		t.Fatal(err)
	}
	if err := client.Tick("arena-meter"); err != nil {
		t.Fatal(err)
	}

	if got := services.From(client.Context()).Arena.Meter().Players; got != 20 {
		t.Fatalf("%d Gopherz after a step, want the 20 bots", got)
	}
}

func TestAPlayerJoinsAndReceivesFrames(t *testing.T) {
	server, app := tests.Server(t, nil)
	world := services.From(app.Context(t.Context())).Arena
	conn := open(t, server.URL)

	write(t, conn, websocket.MessageText, []byte(`{"type":"join","name":"  Ada  "}`))
	kind, data, err := conn.Read(t.Context())
	if err != nil || kind != websocket.MessageText {
		t.Fatalf("first message %v %s, %v, want a welcome", kind, data, err)
	}
	var welcome arena.Welcome
	if err := json.Unmarshal(data, &welcome); err != nil || welcome.Type != "welcome" || welcome.Name != "Ada" ||
		welcome.Protocol != arena.ProtocolVersion || welcome.Faction != arena.FactionGopherz || welcome.ID == 0 {
		t.Fatalf("welcome %+v, %v", welcome, err)
	}

	world.Step()

	kind, data, err = conn.Read(t.Context())
	if err != nil || kind != websocket.MessageBinary || len(data) == 0 || data[0] != 1 {
		t.Fatalf("after a step got %v %v, %v, want a binary frame", kind, data[:min(len(data), 1)], err)
	}
}

func TestASocketThatDoesNotJoinFirstIsClosed(t *testing.T) {
	server, _ := tests.Server(t, nil)
	conn := open(t, server.URL)

	write(t, conn, websocket.MessageBinary, []byte{1, 0, 0, 0, 0, 0, 0})
	_, _, err := conn.Read(t.Context())

	if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("closed with %v, want a policy violation", err)
	}
}

func TestOneAddressCannotHoldMoreSocketsThanItsShare(t *testing.T) {
	server, _ := tests.Server(t, map[string]string{"ARENA_MAX_PER_IP": "1"})
	open(t, server.URL)
	second := open(t, server.URL)

	_, _, err := second.Read(t.Context())

	var closed websocket.CloseError
	if !errors.As(err, &closed) || closed.Code != websocket.StatusTryAgainLater || !strings.Contains(closed.Reason, "Too many games") {
		t.Fatalf("second socket closed with %v, want try again later with a reason", err)
	}
}

func TestAJoinWithNoNameIsClosedWithAReason(t *testing.T) {
	server, _ := tests.Server(t, nil)
	conn := open(t, server.URL)
	write(t, conn, websocket.MessageText, []byte(`{"type":"join","name":"  "}`))

	_, _, err := conn.Read(t.Context())

	var closed websocket.CloseError
	if !errors.As(err, &closed) || closed.Code != websocket.StatusPolicyViolation || closed.Reason != "pick a name to play" {
		t.Fatalf("closed with %v, want 1008 pick a name to play", err)
	}
}

func TestAPingIsAnsweredWithAPongRightAfterTheNextFrame(t *testing.T) {
	server, app := tests.Server(t, nil)
	world := services.From(app.Context(t.Context())).Arena
	conn := open(t, server.URL)
	write(t, conn, websocket.MessageText, []byte(`{"type":"join","name":"Ada"}`))
	if _, _, err := conn.Read(t.Context()); err != nil {
		t.Fatal(err)
	}
	write(t, conn, websocket.MessageText, []byte(`{"type":"ping"}`))
	// The ping and the step race, so the world steps until the pong comes.
	stepping := time.NewTicker(50 * time.Millisecond)
	defer stepping.Stop()
	go func() {
		for range stepping.C {
			world.Step()
		}
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	var before websocket.MessageType
	for {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("no pong: %v", err)
		}
		if kind == websocket.MessageText && string(data) == `{"type":"pong"}` {
			break
		}
		before = kind
	}

	if before != websocket.MessageBinary {
		t.Fatalf("the pong followed a %v message, want a frame", before)
	}
}

func TestOneAddressMayHoldTwentyGames(t *testing.T) {
	server, _ := tests.Server(t, nil)
	for range 20 {
		conn := open(t, server.URL)
		write(t, conn, websocket.MessageText, []byte(`{"type":"join","name":"Ada"}`))
		if kind, data, err := conn.Read(t.Context()); err != nil || kind != websocket.MessageText || !strings.Contains(string(data), `"welcome"`) {
			t.Fatalf("got %v %s, %v, want a welcome", kind, data, err)
		}
	}

	_, _, err := open(t, server.URL).Read(t.Context())

	if websocket.CloseStatus(err) != websocket.StatusTryAgainLater {
		t.Fatalf("21st socket got %v, want try again later", err)
	}
}

func TestASocketThatFloodsTheServerIsClosed(t *testing.T) {
	conn := joined(t)

	for range 300 {
		if err := conn.Write(t.Context(), websocket.MessageBinary, []byte{1, 0, 0, 0, 0, 0, 0}); err != nil {
			break
		}
	}

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	for {
		_, _, err := conn.Read(ctx)
		if err == nil {
			continue
		}
		var closed websocket.CloseError
		if !errors.As(err, &closed) || closed.Code != websocket.StatusPolicyViolation || closed.Reason != "slow down" {
			t.Fatalf("closed with %v, want 1008 slow down", err)
		}

		return
	}
}

// A stalled connection delivers its queued input at once, and play then goes on at the client's pace.
func TestASocketThatCatchesUpAfterAStallStaysOpen(t *testing.T) {
	conn := joined(t)
	// A read that times out closes the socket, so one reader watches it for the whole test.
	ended := make(chan error, 1)
	go func() {
		for {
			if _, _, err := conn.Read(t.Context()); err != nil {
				ended <- err

				return
			}
		}
	}()
	stillOpen := func(wait time.Duration) {
		t.Helper()
		select {
		case err := <-ended:
			t.Fatalf("socket ended with %v, want it still open", err)
		case <-time.After(wait):
		}
	}

	for range 200 {
		write(t, conn, websocket.MessageBinary, []byte{1, 0, 0, 0, 0, 0, 0})
	}
	stillOpen(1500 * time.Millisecond)
	for range 60 {
		write(t, conn, websocket.MessageBinary, []byte{1, 0, 0, 0, 0, 0, 0})
	}
	stillOpen(300 * time.Millisecond)
}

func joined(t *testing.T) *websocket.Conn {
	t.Helper()
	server, _ := tests.Server(t, nil)
	conn := open(t, server.URL)
	write(t, conn, websocket.MessageText, []byte(`{"type":"join","name":"Ada"}`))
	if _, _, err := conn.Read(t.Context()); err != nil {
		t.Fatal(err)
	}

	return conn
}

func open(t *testing.T, url string) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(url, "http")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.CloseNow() })

	return conn
}

func TestASocketThatNeverJoinsIsClosedWithAReason(t *testing.T) {
	server, _ := tests.Server(t, nil)
	conn := open(t, server.URL)

	_, _, err := conn.Read(t.Context())

	if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("closed with %v, want a policy violation", err)
	}
}
