package arena

import (
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"math"
	"os"
	"reflect"
	"testing"
)

type vectorFile[T any] struct {
	Cases []struct {
		Name    string          `json:"name"`
		Value   json.RawMessage `json:"value"`
		Decoded T               `json:"decoded"`
		Hex     string          `json:"hex"`
	} `json:"cases"`
	Invalid []struct {
		Name string `json:"name"`
		Hex  string `json:"hex"`
	} `json:"invalid"`
}

type textVectors struct {
	Client []json.RawMessage `json:"client"`
	Server []json.RawMessage `json:"server"`
	Link   []json.RawMessage `json:"link"`
}

// vectorEvent mirrors a link event in the vector files, where the type is a name.
type vectorEvent struct {
	Type      string  `json:"type"`
	BulletID  uint32  `json:"bulletId"`
	ShooterID uint32  `json:"shooterId"`
	VictimID  uint32  `json:"victimId"`
	PlayerID  uint32  `json:"playerId"`
	PowerUpID uint8   `json:"powerUpId"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	Angle     float64 `json:"angle"`
}

type vectorTick struct {
	Tick    uint32        `json:"tick"`
	Players []Player      `json:"players"`
	Events  []vectorEvent `json:"events"`
}

var eventTypes = map[string]EventType{
	"bullet": EventBullet, "special": EventSpecial, "claim": EventClaim, "pickup": EventPickup,
	"spawn": EventSpawn, "hit": EventHit, "kill": EventKill,
}

func (v vectorTick) tick() LinkTick {
	tick := LinkTick{Tick: v.Tick, Players: v.Players, Events: make([]Event, len(v.Events))}
	for i, e := range v.Events {
		tick.Events[i] = Event{
			Type: eventTypes[e.Type], BulletID: e.BulletID, ShooterID: e.ShooterID, VictimID: e.VictimID,
			PlayerID: e.PlayerID, PowerUpID: e.PowerUpID, X: e.X, Y: e.Y, Angle: e.Angle,
		}
	}
	if len(tick.Players) == 0 {
		tick.Players = nil
	}
	if len(tick.Events) == 0 {
		tick.Events = nil
	}

	return tick
}

func load[T any](t *testing.T, name string) T {
	t.Helper()
	data, err := fs.ReadFile(os.DirFS("../protocol/vectors"), name)
	if err != nil {
		t.Fatalf("read %s: %v (run make protocol-sync)", name, err)
	}
	var vectors T
	if err := json.Unmarshal(data, &vectors); err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}

	return vectors
}

func parse[T any](t *testing.T, raw json.RawMessage) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("parse vector value: %v", err)
	}

	return value
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("bad hex in vector: %v", err)
	}

	return b
}

func TestFramesEncodeToTheGoldenBytes(t *testing.T) {
	for _, c := range load[vectorFile[Frame]](t, "frame.json").Cases {
		t.Run(c.Name, func(t *testing.T) {
			value := parse[Frame](t, c.Value)
			if got := hex.EncodeToString(AppendFrame(nil, &value)); got != c.Hex {
				t.Fatalf("frame bytes\n got %s\nwant %s", got, c.Hex)
			}
		})
	}
}

func TestInputsDecodeFromTheGoldenBytes(t *testing.T) {
	vectors := load[vectorFile[Input]](t, "input.json")
	for _, c := range vectors.Cases {
		t.Run(c.Name, func(t *testing.T) {
			got, err := DecodeInput(mustHex(t, c.Hex))
			if err != nil || got != c.Decoded {
				t.Fatalf("decoded %+v, %v, want %+v", got, err, c.Decoded)
			}
		})
	}
	for _, c := range vectors.Invalid {
		t.Run("rejects "+c.Name, func(t *testing.T) {
			if _, err := DecodeInput(mustHex(t, c.Hex)); err == nil {
				t.Fatal("decoded an invalid input")
			}
		})
	}
}

func TestLinkTicksRoundTripTheGoldenBytes(t *testing.T) {
	vectors := load[vectorFile[vectorTick]](t, "link.json")
	for _, c := range vectors.Cases {
		t.Run(c.Name, func(t *testing.T) {
			value := parse[vectorTick](t, c.Value).tick()
			if got := hex.EncodeToString(AppendLinkTick(nil, &value)); got != c.Hex {
				t.Fatalf("tick bytes\n got %s\nwant %s", got, c.Hex)
			}
			got, err := DecodeLinkTick(mustHex(t, c.Hex))
			if want := c.Decoded.tick(); err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("decoded %+v, %v\nwant %+v", got, err, want)
			}
		})
	}
	for _, c := range vectors.Invalid {
		t.Run("rejects "+c.Name, func(t *testing.T) {
			if _, err := DecodeLinkTick(mustHex(t, c.Hex)); err == nil {
				t.Fatal("decoded an invalid tick")
			}
		})
	}
}

func TestTextMessagesMatchTheVectors(t *testing.T) {
	vectors := load[textVectors](t, "text.json")
	lists := []struct {
		messages []json.RawMessage
		types    map[string]func() any
	}{
		{vectors.Client, map[string]func() any{"join": func() any { return &Join{} }}},
		{vectors.Server, map[string]func() any{
			"welcome": func() any { return &Welcome{} },
			"death":   func() any { return &Death{} },
			"scores":  func() any { return &Scores{} },
			"meter":   func() any { return &MeterMessage{} },
		}},
		{vectors.Link, map[string]func() any{
			"hello":  func() any { return &Hello{} },
			"scores": func() any { return &LinkScores{} },
			"meter":  func() any { return &LinkMeter{} },
		}},
	}

	for _, list := range lists {
		for _, raw := range list.messages {
			var header struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal(raw, &header); err != nil || list.types[header.Type] == nil {
				t.Fatalf("no Go type for %s", raw)
			}
			message := list.types[header.Type]()
			if err := json.Unmarshal(raw, message); err != nil {
				t.Fatalf("%s: %v", raw, err)
			}
			encoded, err := json.Marshal(message)
			if err != nil || !jsonEqual(t, encoded, raw) {
				t.Fatalf("%s encodes as %s, %v", raw, encoded, err)
			}
		}
	}
}

func TestBadNumbersAndUnknownEventsEncodeSafely(t *testing.T) {
	tick := LinkTick{
		Players: []Player{{ID: 1, X: math.NaN(), Y: math.Inf(1), Angle: math.Inf(-1)}},
		Events:  []Event{{}, {Type: EventSpawn, PowerUpID: 3}, {Type: EventKill + 1}},
	}

	got, err := DecodeLinkTick(AppendLinkTick(nil, &tick))

	want := LinkTick{
		Players: []Player{{ID: 1, X: 0, Y: maxPosition, Angle: 0}},
		Events:  []Event{{Type: EventSpawn, PowerUpID: 3}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("decoded %+v, %v, want %+v", got, err, want)
	}
}

func jsonEqual(t *testing.T, a, b []byte) bool {
	t.Helper()
	var left, right any
	if json.Unmarshal(a, &left) != nil || json.Unmarshal(b, &right) != nil {
		t.Fatal("invalid JSON")
	}

	return reflect.DeepEqual(left, right)
}

func TestTheMapKeepsEverythingInsideTheArena(t *testing.T) {
	m, err := LoadMap()
	if err != nil {
		t.Fatalf("load map: %v", err)
	}
	if m.Width != 3000 || m.Height != 2000 || len(m.Obstacles) == 0 || len(m.PowerUps) == 0 {
		t.Fatalf("map %vx%v with %d obstacles and %d power-ups", m.Width, m.Height, len(m.Obstacles), len(m.PowerUps))
	}
	inside := func(x, y, w, h float64) bool { return x >= 0 && y >= 0 && x+w <= m.Width && y+h <= m.Height }
	for i, o := range m.Obstacles {
		box := inside(o.X, o.Y, o.W, o.H)
		if o.Kind == "circle" {
			box = inside(o.X-o.R, o.Y-o.R, 2*o.R, 2*o.R)
		}
		if !box {
			t.Errorf("obstacle %d %+v leaves the arena", i, o)
		}
	}
	for faction, s := range m.Spawns {
		if !inside(s.X, s.Y, s.W, s.H) {
			t.Errorf("%s spawn %+v leaves the arena", faction, s)
		}
	}
	for i, p := range m.PowerUps {
		if int(p.ID) != i || !inside(p.X, p.Y, 0, 0) {
			t.Errorf("power-up %d %+v is misnumbered or outside the arena", i, p)
		}
	}
}
