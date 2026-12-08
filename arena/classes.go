package arena

import "time"

// Troop classes from protocol/PROTOCOL.md, by their wire number.
const (
	ClassGrunt uint8 = iota
	ClassHeavy
	ClassScout
	ClassSniper
	ClassMedic
)

// Class is one troop class's numbers, shared with the Crustaceanz server.
type Class struct {
	Name         string
	Radius       float64
	HP           uint8
	Speed        float64
	Damage       uint8
	Range        float64
	FireInterval float64
	Sight        float64
	// KeepAway is how close a bot lets the nearest enemy come before it sidesteps.
	KeepAway float64
	// Wait is how long an IP address waits between the troops of this class it adds.
	Wait time.Duration
}

var classes = [...]Class{
	ClassGrunt:  {Name: "grunt", Radius: 20, HP: 100, Speed: 260, Damage: 20, Range: 900, FireInterval: 0.25, Sight: 900, KeepAway: 300, Wait: time.Second},
	ClassHeavy:  {Name: "heavy", Radius: 40, HP: 250, Speed: 170, Damage: 35, Range: 900, FireInterval: 0.5, Sight: 900, KeepAway: 300, Wait: 5 * time.Second},
	ClassScout:  {Name: "scout", Radius: 14, HP: 50, Speed: 360, Damage: 15, Range: 700, FireInterval: 0.25, Sight: 1300, KeepAway: 300, Wait: 2 * time.Second},
	ClassSniper: {Name: "sniper", Radius: 20, HP: 80, Speed: 220, Damage: 60, Range: 1600, FireInterval: 1.25, Sight: 1600, KeepAway: 900, Wait: 3 * time.Second},
	ClassMedic:  {Name: "medic", Radius: 20, HP: 100, Speed: 260, Damage: 10, Range: 700, FireInterval: 0.4, Sight: 900, KeepAway: 300, Wait: 3 * time.Second},
}

const (
	// maxHeavies caps the Heavies a side has alive at once.
	maxHeavies = 20
	// maxRadius is the largest class radius, so a bullet's search covers every troop it can touch.
	maxRadius = 40.0
	// healRange and healRate: a Medic heals every other ally this close by this many HP a second.
	healRange = 150.0
	healRate  = 5.0

	// iceGrip is how much of the gap to its wanted velocity a troop on ice closes a second.
	iceGrip = 2.0
	// waterSlow is a troop's speed in water, as a share of its speed.
	waterSlow = 0.5
	// hazeSight is bot sight in fog or a sandstorm, as a share of the class's sight.
	hazeSight = 0.5
	// A sandstorm blows for stormFor seconds of every stormEvery, from the start of the battle.
	stormEvery = 300.0
	stormFor   = 120.0
)

// baseRotation is the classes base troops take in turn, restarting each battle: 60% grunts and
// 10% of each other class, the same on both sides.
var baseRotation = [...]uint8{ClassGrunt, ClassHeavy, ClassGrunt, ClassScout, ClassGrunt, ClassSniper, ClassGrunt, ClassMedic, ClassGrunt, ClassGrunt}

// ClassNamed is the wire number of the class with the name, and false for an unknown name.
func ClassNamed(name string) (uint8, bool) {
	for c, class := range classes {
		if class.Name == name {
			return uint8(c), true
		}
	}

	return 0, false
}

// classOf is the class with the wire number c. An unknown number fights as a grunt.
func classOf(c uint8) Class {
	if int(c) < len(classes) {
		return classes[c]
	}

	return classes[ClassGrunt]
}

// PerClass holds one value for each class, sent as an object keyed by class name.
type PerClass[T any] struct {
	Grunt  T `json:"grunt"`
	Heavy  T `json:"heavy"`
	Scout  T `json:"scout"`
	Sniper T `json:"sniper"`
	Medic  T `json:"medic"`
}

// at is the value of class c. An unknown class counts as a grunt.
func (p *PerClass[T]) at(c uint8) *T {
	switch c {
	case ClassHeavy:
		return &p.Heavy
	case ClassScout:
		return &p.Scout
	case ClassSniper:
		return &p.Sniper
	case ClassMedic:
		return &p.Medic
	default:
		return &p.Grunt
	}
}

// ClassTotals are one class's numbers for a faction in a battle.
type ClassTotals struct {
	Fielded int `json:"fielded"`
	Kills   int `json:"kills"`
	Deaths  int `json:"deaths"`
}

func addClassTotals(earlier, later PerClass[ClassTotals]) PerClass[ClassTotals] {
	for c := range uint8(len(classes)) {
		total, more := later.at(c), earlier.at(c)
		total.Fielded += more.Fielded
		total.Kills += more.Kills
		total.Deaths += more.Deaths
	}

	return later
}

// betterAces keeps the better Ace of each class.
func betterAces(x, y PerClass[*Ace]) PerClass[*Ace] {
	for c := range uint8(len(classes)) {
		*x.at(c) = betterAce(*x.at(c), *y.at(c))
	}

	return x
}
