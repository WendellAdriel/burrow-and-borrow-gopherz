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

// Map is the shared battlefield from protocol/map.json, with its obstacles indexed by grid square.
type Map struct {
	Width     float64         `json:"width"`
	Height    float64         `json:"height"`
	Spawns    map[string]Rect `json:"spawns"`
	Obstacles []Obstacle      `json:"obstacles"`
	PowerUps  []PowerUpSpot   `json:"powerUps"`

	cols  int
	cells [][]int
}

// LoadMap parses the embedded protocol/map.json, rejecting unknown obstacle and power-up kinds.
func LoadMap() (Map, error) {
	var m Map
	if err := json.Unmarshal(protocol.Map, &m); err != nil {
		return Map{}, err
	}
	for i, o := range m.Obstacles {
		if o.Kind != "rect" && o.Kind != "circle" {
			return Map{}, fmt.Errorf("obstacle %d has unknown kind %q", i, o.Kind)
		}
	}
	for i, p := range m.PowerUps {
		if p.Kind != "speed" && p.Kind != "rapid" {
			return Map{}, fmt.Errorf("power-up %d has unknown kind %q", i, p.Kind)
		}
	}
	m.index()

	return m, nil
}
