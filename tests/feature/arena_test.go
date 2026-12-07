package feature_test

import (
	"context"
	"encoding/binary"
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

var view = []byte(`{"type":"view","x":80,"y":2000,"w":300,"h":1000}`)

func TestTheStepTickAdvancesTheWar(t *testing.T) {
	client := tests.New(t)

	if err := client.Tick("arena-step"); err != nil {
		t.Fatal(err)
	}
	if err := client.Tick("arena-meter"); err != nil {
		t.Fatal(err)
	}

	if got := services.From(client.Context()).Arena.Meter().Troops; got != 20 {
		t.Fatalf("%d Gopherz after a step, want the 20 base troops", got)
	}
}

func TestAViewerSeesTheTroopsInItsViewAndTheWholeBattleOnTheMinimap(t *testing.T) {
	server, app := tests.Server(t, nil)
	world := services.From(app.Context(t.Context())).Arena
	conn := open(t, server.URL)

	var welcome arena.Welcome
	if kind, data, err := conn.Read(t.Context()); err != nil || kind != websocket.MessageText ||
		json.Unmarshal(data, &welcome) != nil || welcome.Protocol != arena.ProtocolVersion || welcome.Server != arena.FactionGopherz {
		t.Fatalf("first message %v %s, %v, want a welcome from Gopherz", kind, data, err)
	}

	if got := troopsInFrame(t, conn, world, view); got != 20 {
		t.Fatalf("%d troops in a view of the spawn zone, want all 20", got)
	}
	if got := troopsInFrame(t, conn, world, []byte(`{"type":"view","x":6000,"y":500,"w":1000,"h":600}`)); got != 0 {
		t.Fatalf("%d troops in a view far from the spawn zone, want none", got)
	}

	if err := world.Measure(); err != nil {
		t.Fatal(err)
	}
	var minimap []byte
	battle := false
	for minimap == nil || !battle {
		kind, data, err := conn.Read(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case kind == websocket.MessageBinary && data[0] == 2:
			minimap = data
		case kind == websocket.MessageText:
			battle = strings.Contains(string(data), `"type":"battle"`)
		}
	}
	if dots := binary.LittleEndian.Uint16(minimap[1:]); dots != 20 {
		t.Fatalf("minimap has %d troops, want the 20 Gopherz", dots)
	}
}

// troopsInFrame sends the view, steps until a frame follows it, and counts that frame's troops.
func troopsInFrame(t *testing.T, conn *websocket.Conn, world *arena.Arena, view []byte) int {
	t.Helper()
	write(t, conn, websocket.MessageText, view)
	time.Sleep(50 * time.Millisecond)
	world.Step()
	world.Step()

	for {
		kind, data, err := conn.Read(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if kind == websocket.MessageBinary && data[0] == 1 {
			return int(binary.LittleEndian.Uint16(data[14:]))
		}
	}
}

func TestOneAddressMayWatchTwentyTimes(t *testing.T) {
	server, _ := tests.Server(t, nil)
	for range 20 {
		conn := open(t, server.URL)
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
	conn := watching(t)

	for range 300 {
		if err := conn.Write(t.Context(), websocket.MessageText, view); err != nil {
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

// A stalled connection delivers its queued views at once, and then goes on at the client's pace.
func TestASocketThatCatchesUpAfterAStallStaysOpen(t *testing.T) {
	conn := watching(t)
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
		write(t, conn, websocket.MessageText, view)
	}
	stillOpen(1500 * time.Millisecond)
	for range 60 {
		write(t, conn, websocket.MessageText, view)
	}
	stillOpen(300 * time.Millisecond)
}

func watching(t *testing.T) *websocket.Conn {
	t.Helper()
	server, _ := tests.Server(t, nil)
	conn := open(t, server.URL)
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
