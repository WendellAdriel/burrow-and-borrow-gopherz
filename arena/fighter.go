package arena

import "sync/atomic"

// Input is what a troop's goroutine decides each step: where to walk, where to aim, and whether to
// shoot or use the special.
type Input struct {
	Fire      bool
	Special   bool
	MoveAngle float64
	MovePower uint8
	AimAngle  float64
}

// Fighter is one Gopher on the battlefield. Its goroutine sets its input and the arena's step moves
// it, so its state is guarded by the arena's lock while input is a lock-free atomic.
type Fighter struct {
	ID            uint32
	Adjective     uint8
	Noun          uint8
	Class         uint8
	Reinforcement bool

	x, y, angle float64
	// vx and vy are the troop's velocity, which ice only changes slowly.
	vx, vy         float64
	hp             uint8
	alive          bool
	bornAt         float64
	protectedUntil float64
	speedUntil     float64
	rapidUntil     float64
	damageUntil    float64
	ricochetUntil  float64
	// overshield is the damage the troop's overshield still absorbs.
	overshield     uint8
	specialReadyAt float64
	// healCarry is healing short of a whole HP, kept for the next step.
	healCarry  float64
	nextFireAt float64
	wasFiring  bool

	input atomic.Pointer[Input]
	wake  chan struct{}
	done  chan struct{}
}

func newFighter(id uint32, reinforcement bool) *Fighter {
	adjective, noun := randomTag(FactionGopherz)

	return &Fighter{
		ID:            id,
		Adjective:     adjective,
		Noun:          noun,
		Reinforcement: reinforcement,
		wake:          make(chan struct{}, 1),
		done:          make(chan struct{}),
	}
}

// SetInput replaces the troop's controls; the next step applies them.
func (p *Fighter) SetInput(input Input) {
	p.input.Store(&input)
}

// Input returns the troop's latest controls.
func (p *Fighter) Input() Input {
	if input := p.input.Load(); input != nil {
		return *input
	}

	return Input{}
}

// Tag is the troop's name on the battlefield, such as "Brave Gopher".
func (p *Fighter) Tag() string {
	return Tag(FactionGopherz, p.Adjective, p.Noun)
}

// wakeUp tells the troop's goroutine a step happened, dropping the signal if one is pending.
func (p *Fighter) wakeUp() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// flags returns the troop record flags at the world time now.
func (p *Fighter) flags(now float64) uint8 {
	var flags uint8
	if p.Reinforcement {
		flags |= FlagReinforcement
	}
	if active(now, p.protectedUntil) {
		flags |= FlagProtected
	}
	if active(now, p.speedUntil) {
		flags |= FlagSpeed
	}
	if active(now, p.rapidUntil) {
		flags |= FlagRapid
	}
	if active(now, p.damageUntil) {
		flags |= FlagDamage
	}
	if active(now, p.ricochetUntil) {
		flags |= FlagRicochet
	}
	if p.overshield > 0 {
		flags |= FlagOvershield
	}

	return flags
}

func (p *Fighter) record(now float64) Troop {
	return Troop{
		ID: p.ID, X: p.x, Y: p.y, Angle: p.angle, HP: p.hp, Flags: p.flags(now),
		Adjective: p.Adjective, Noun: p.Noun, Class: p.Class,
	}
}
