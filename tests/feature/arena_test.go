package feature_test

import (
	"encoding/json"
	"strings"
	"testing"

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

	if websocket.CloseStatus(err) != websocket.StatusTryAgainLater {
		t.Fatalf("second socket closed with %v, want try again later", err)
	}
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
