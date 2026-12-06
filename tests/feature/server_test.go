package feature_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"app/tests"
)

func TestHomeRedirectsToTheClient(t *testing.T) {
	client := tests.New(t)

	client.Get("/").AssertRedirect(tests.ClientURL)
}

func TestGameSocketEchoesMessages(t *testing.T) {
	conn, _ := dial(t, "/ws", "")

	write(t, conn, websocket.MessageBinary, []byte{1, 2, 3})

	assertRead(t, conn, websocket.MessageBinary, []byte{1, 2, 3})
}

func TestLinkRefusesAWrongSecret(t *testing.T) {
	_, response := dial(t, "/link", "wrong")

	if response == nil || response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("got %v, want a 401 handshake", response)
	}
}

func TestLinkAcceptsTheSharedSecret(t *testing.T) {
	conn, _ := dial(t, "/link", tests.LinkSecret)

	write(t, conn, websocket.MessageText, []byte("ping"))

	assertRead(t, conn, websocket.MessageText, []byte("ping"))
}

func dial(t *testing.T, path, secret string) (*websocket.Conn, *http.Response) {
	t.Helper()

	server := tests.Server(t, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)

	options := &websocket.DialOptions{}
	if secret != "" {
		options.HTTPHeader = http.Header{"Authorization": {"Bearer " + secret}}
	}

	conn, response, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+path, options)
	if err != nil {
		return nil, response
	}
	t.Cleanup(func() { _ = conn.CloseNow() })

	return conn, response
}

func write(t *testing.T, conn *websocket.Conn, kind websocket.MessageType, data []byte) {
	t.Helper()

	if conn == nil {
		t.Fatal("no connection")
	}
	if err := conn.Write(t.Context(), kind, data); err != nil {
		t.Fatal(err)
	}
}

func assertRead(t *testing.T, conn *websocket.Conn, wantKind websocket.MessageType, want []byte) {
	t.Helper()

	kind, data, err := conn.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if kind != wantKind || string(data) != string(want) {
		t.Fatalf("got %v %q, want %v %q", kind, data, wantKind, want)
	}
}
