package arena

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// fakeCrustaceanz is a /link endpoint that greets as Crustaceanz, sends one tick with a mirror, and
// reports the Authorization header and the first message it got back.
func fakeCrustaceanz(t *testing.T) (url string, auth, first chan string) {
	t.Helper()
	auth, first = make(chan string, 4), make(chan string, 4)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth <- r.Header.Get("Authorization")
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.CloseNow() }()

		hello, _ := json.Marshal(Hello{Type: "hello", Protocol: ProtocolVersion, Faction: FactionCrustaceanz})
		_, data, err := conn.Read(r.Context())
		if err != nil {
			return
		}
		first <- string(data)
		_ = conn.Write(r.Context(), websocket.MessageText, hello)
		tick := AppendLinkTick(nil, &LinkTick{Players: []Player{crab(1, 100, 100, 0)}})
		_ = conn.Write(r.Context(), websocket.MessageBinary, tick)

		_, _, _ = conn.Read(r.Context())
	}))
	t.Cleanup(server.Close)

	return "ws" + strings.TrimPrefix(server.URL, "http"), auth, first
}

func eventually(t *testing.T, what string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !check() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRedialLinksToThePeerAndMirrorsItsPlayers(t *testing.T) {
	a := newArena(t, 0)
	url, auth, first := fakeCrustaceanz(t)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	a.Redial(ctx, url, "s3cret")

	if got := <-auth; got != "Bearer s3cret" {
		t.Fatalf("authorization %q, want the bearer secret", got)
	}
	if got := <-first; !strings.Contains(got, `"faction":"gopherz"`) {
		t.Fatalf("first message %s, want the Gopherz hello", got)
	}
	eventually(t, "the mirror arrives", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		_, ok := a.peer.players[CrustaceanBit|1]

		return a.linked() && ok
	})

	a.Redial(ctx, url, "s3cret")
	select {
	case <-auth:
		t.Fatal("dialed again while the link was up")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestRedialBacksOffWhileThePeerIsDown(t *testing.T) {
	a := newArena(t, 0)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	a.Redial(ctx, "ws://127.0.0.1:1/link", "s3cret")
	eventually(t, "the failed dial settles", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()

		return !a.dialer.busy && !a.dialer.next.IsZero()
	})

	a.mu.Lock()
	wait, backoff := time.Until(a.dialer.next), a.dialer.backoff
	a.mu.Unlock()
	if wait <= 0 || wait > firstBackoff || backoff != 2*firstBackoff {
		t.Fatalf("next dial in %s with backoff %s, want about %s then %s", wait, backoff, firstBackoff, 2*firstBackoff)
	}
}
