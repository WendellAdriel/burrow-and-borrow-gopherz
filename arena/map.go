package arena

import (
	"encoding/json"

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

// Map is the shared arena from protocol/map.json.
type Map struct {
	Width     float64         `json:"width"`
	Height    float64         `json:"height"`
	Spawns    map[string]Rect `json:"spawns"`
	Obstacles []Obstacle      `json:"obstacles"`
	PowerUps  []PowerUpSpot   `json:"powerUps"`
}

// LoadMap parses the embedded protocol/map.json.
func LoadMap() (Map, error) {
	var m Map
	err := json.Unmarshal(protocol.Map, &m)

	return m, err
}
