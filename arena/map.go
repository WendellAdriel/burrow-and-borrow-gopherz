package arena

import (
	"encoding/json"
	"fmt"

	"app/protocol"
)

type Rect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// Obstacle is a "rect" (X, Y, W, H) or a "circle" (center X, Y and radius R).
type Obstacle struct {
	Kind string  `json:"kind"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	W    float64 `json:"w"`
	H    float64 `json:"h"`
	R    float64 `json:"r"`
}

type PowerUpSpot struct {
	ID   uint8   `json:"id"`
	Kind string  `json:"kind"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
}

// Zone is a patch of terrain: "ice" troops slide on, or "water" that slows them.
type Zone struct {
	Kind string `json:"kind"`
	Rect
}

// Spot is a place on the map, such as where an airdrop lands.
type Spot struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

const (
	zoneIce   = "ice"
	zoneWater = "water"
)

// zoneAt is the kind of terrain zone at the point, or "" for plain ground.
func (m *Map) zoneAt(x, y float64) string {
	for _, z := range m.Zones {
		if x >= z.X && x <= z.X+z.W && y >= z.Y && y <= z.Y+z.H {
			return z.Kind
		}
	}

	return ""
}

// Arenas are the battlefields in the order battles take them, one per UTC hour.
var Arenas = []string{"forest", "desert", "snow", "swamp", "ruins"}

// ArenaFor is the arena of the battle that starts at the Unix second id.
func ArenaFor(id int64) string {
	n := int64(len(Arenas))
	hour := id / 3600
	if id%3600 < 0 {
		hour--
	}

	return Arenas[(hour%n+n)%n]
}

// Map is a shared battlefield from protocol/maps, with its obstacles indexed by grid square.
type Map struct {
	Arena     string          `json:"arena"`
	Width     float64         `json:"width"`
	Height    float64         `json:"height"`
	Spawns    map[string]Rect `json:"spawns"`
	Obstacles []Obstacle      `json:"obstacles"`
	PowerUps  []PowerUpSpot   `json:"powerUps"`
	Zones     []Zone          `json:"zones"`
	Airdrops  []Spot          `json:"airdrops"`
	Fog       bool            `json:"fog"`
	Sandstorm bool            `json:"sandstorm"`

	cols  int
	cells [][]int
}

// LoadMap parses the arena's embedded protocol/maps file, rejecting unknown obstacle, power-up and
// zone kinds.
func LoadMap(arena string) (Map, error) {
	data, err := protocol.Maps.ReadFile("maps/" + arena + ".json")
	if err != nil {
		return Map{}, err
	}
	var m Map
	if err := json.Unmarshal(data, &m); err != nil {
		return Map{}, err
	}
	for i, o := range m.Obstacles {
		if o.Kind != "rect" && o.Kind != "circle" {
			return Map{}, fmt.Errorf("obstacle %d has unknown kind %q", i, o.Kind)
		}
	}
	for i, p := range m.PowerUps {
		if _, ok := powerUpKinds[p.Kind]; !ok {
			return Map{}, fmt.Errorf("power-up %d has unknown kind %q", i, p.Kind)
		}
	}
	for i, z := range m.Zones {
		if z.Kind != zoneIce && z.Kind != zoneWater {
			return Map{}, fmt.Errorf("zone %d has unknown kind %q", i, z.Kind)
		}
	}
	m.index()

	return m, nil
}
