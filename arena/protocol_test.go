package arena

import (
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"math"
	"os"
	"reflect"
	"slices"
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
	Viewer []json.RawMessage `json:"viewer"`
	Server []json.RawMessage `json:"server"`
	Link   []json.RawMessage `json:"link"`
	Stats  []json.RawMessage `json:"stats"`
}

// vectorEvent mirrors a link event in the vector files, where the type is a name.
type vectorEvent struct {
	Type      string  `json:"type"`
	BulletID  uint32  `json:"bulletId"`
	ShooterID uint32  `json:"shooterId"`
	VictimID  uint32  `json:"victimId"`
	TroopID   uint32  `json:"troopId"`
	PowerUpID uint8   `json:"powerUpId"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	Angle     float64 `json:"angle"`
	Class     uint8   `json:"class"`
	Flags     uint8   `json:"flags"`
}

type vectorTick struct {
	Tick   uint32        `json:"tick"`
	Troops []Troop       `json:"troops"`
	Events []vectorEvent `json:"events"`
}

var eventTypes = map[string]EventType{
	"bullet": EventBullet, "special": EventSpecial, "claim": EventClaim, "pickup": EventPickup,
	"spawn": EventSpawn, "hit": EventHit, "kill": EventKill,
}

func (v vectorTick) tick() LinkTick {
	tick := LinkTick{Tick: v.Tick, Troops: v.Troops, Events: make([]Event, len(v.Events))}
	for i, e := range v.Events {
		tick.Events[i] = Event{
			Type: eventTypes[e.Type], BulletID: e.BulletID, ShooterID: e.ShooterID, VictimID: e.VictimID,
			TroopID: e.TroopID, PowerUpID: e.PowerUpID, X: e.X, Y: e.Y, Angle: e.Angle, Class: e.Class, Flags: e.Flags,
		}
	}
	if len(tick.Troops) == 0 {
		tick.Troops = nil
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

func TestMinimapsEncodeToTheGoldenBytes(t *testing.T) {
	type minimap struct {
		Troops []Dot `json:"troops"`
	}
	for _, c := range load[vectorFile[minimap]](t, "minimap.json").Cases {
		t.Run(c.Name, func(t *testing.T) {
			value := parse[minimap](t, c.Value)
			if got := hex.EncodeToString(AppendMinimap(nil, value.Troops)); got != c.Hex {
				t.Fatalf("minimap bytes\n got %s\nwant %s", got, c.Hex)
			}
		})
	}
}

func TestTagsReadTheSharedWords(t *testing.T) {
	vectors := load[struct {
		Cases []struct {
			Faction   Faction `json:"faction"`
			Adjective uint8   `json:"adjective"`
			Noun      uint8   `json:"noun"`
			Tag       string  `json:"tag"`
		} `json:"cases"`
	}](t, "tags.json")
	for _, c := range vectors.Cases {
		if got := Tag(c.Faction, c.Adjective, c.Noun); got != c.Tag {
			t.Errorf("Tag(%s, %d, %d) = %q, want %q", c.Faction, c.Adjective, c.Noun, got, c.Tag)
		}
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
		{vectors.Viewer, map[string]func() any{"view": func() any { return &View{} }}},
		{vectors.Server, map[string]func() any{
			"welcome": func() any { return &Welcome{} },
			"battle":  func() any { return &BattleMessage{} },
		}},
		{vectors.Link, map[string]func() any{
			"hello": func() any { return &Hello{} },
			"stats": func() any { return &LinkStats{} },
		}},
		{vectors.Stats, map[string]func() any{"": func() any { return &Battle{} }}},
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
		Troops: []Troop{{ID: 1, X: math.NaN(), Y: math.Inf(1), Angle: math.Inf(-1)}},
		Events: []Event{{}, {Type: EventSpawn, PowerUpID: 3}, {Type: EventKill + 1}},
	}

	got, err := DecodeLinkTick(AppendLinkTick(nil, &tick))

	want := LinkTick{
		Troops: []Troop{{ID: 1, X: 0, Y: maxPosition, Angle: 0}},
		Events: []Event{{Type: EventSpawn, PowerUpID: 3}},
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

func TestEveryArenaKeepsEverythingInsideAndMirrored(t *testing.T) {
	for _, arena := range Arenas {
		t.Run(arena, func(t *testing.T) {
			m, err := LoadMap(arena)
			if err != nil {
				t.Fatalf("load map: %v", err)
			}
			if m.Arena != arena || m.Width != 8000 || m.Height != 5000 || len(m.Obstacles) == 0 || len(m.PowerUps) == 0 || len(m.Airdrops) != 6 {
				t.Fatalf("map %q %vx%v with %d obstacles, %d power-ups and %d airdrops", m.Arena, m.Width, m.Height, len(m.Obstacles), len(m.PowerUps), len(m.Airdrops))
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
				for i := range 400 {
					x, y := s.X+troopRadius+float64(i%20)*(s.W-2*troopRadius)/19, s.Y+troopRadius+float64(i/20)*(s.H-2*troopRadius)/19
					if m.blocked(x, y, troopRadius) {
						t.Errorf("%s spawn has an obstacle at (%v, %v)", faction, x, y)
					}
				}
			}
			for i, p := range m.PowerUps {
				if int(p.ID) != i || !inside(p.X, p.Y, 0, 0) || m.blocked(p.X, p.Y, troopRadius) {
					t.Errorf("power-up %d %+v is misnumbered, outside the arena or blocked", i, p)
				}
			}
			for i, z := range m.Zones {
				if !inside(z.X, z.Y, z.W, z.H) {
					t.Errorf("zone %d %+v leaves the arena", i, z)
				}
			}
			for i, d := range m.Airdrops {
				if d.X != m.Width/2 || m.blocked(d.X, d.Y, troopRadius) {
					t.Errorf("airdrop %d %+v is off the center line or blocked", i, d)
				}
			}

			// Every obstacle, zone and power-up spot has its mirror on the other half.
			mirrored := func(x float64) float64 { return m.Width - x }
			for _, o := range m.Obstacles {
				want := Obstacle{Kind: o.Kind, X: mirrored(o.X) - o.W, Y: o.Y, W: o.W, H: o.H, R: o.R}
				if o.Kind == "circle" {
					want.X = mirrored(o.X)
				}
				if !slices.Contains(m.Obstacles, want) {
					t.Errorf("obstacle %+v has no mirror", o)
				}
			}
			for _, z := range m.Zones {
				if !slices.Contains(m.Zones, Zone{Kind: z.Kind, Rect: Rect{X: mirrored(z.X) - z.W, Y: z.Y, W: z.W, H: z.H}}) {
					t.Errorf("zone %+v has no mirror", z)
				}
			}
			for _, p := range m.PowerUps {
				twin := m.PowerUps[p.ID^1]
				if twin.Kind != p.Kind || twin.X != mirrored(p.X) || twin.Y != p.Y {
					t.Errorf("power-up %+v has no mirror", p)
				}
			}
		})
	}
}

func TestEachBattleIsFoughtInTheArenaOfItsHour(t *testing.T) {
	var vectors struct {
		Order []string `json:"order"`
		Cases []struct {
			Battle int64  `json:"battle"`
			Arena  string `json:"arena"`
		} `json:"cases"`
	}
	data, err := os.ReadFile("../protocol/vectors/arenas.json")
	if err != nil || json.Unmarshal(data, &vectors) != nil {
		t.Fatalf("read arenas.json: %v", err)
	}
	if !slices.Equal(Arenas, vectors.Order) {
		t.Fatalf("arenas %v, want %v", Arenas, vectors.Order)
	}
	for _, c := range vectors.Cases {
		if got := ArenaFor(c.Battle); got != c.Arena {
			t.Errorf("battle %d in %s, want %s", c.Battle, got, c.Arena)
		}
	}
}
