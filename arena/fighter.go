package arena

import (
	"fmt"
	"strings"
	"sync/atomic"
	"unicode"
)

// anonymousName is shown for players who pick no name.
const anonymousName = "Nameless gopher"

// peerAnonymousName is what the Crustaceanz server shows for crabs that pick no name.
const peerAnonymousName = "Nameless crab"

// Fighter is one Gopher in the arena. Its goroutine sets its input and the arena's step moves it,
// so its state is guarded by the arena's lock while input is a lock-free atomic.
type Fighter struct {
	ID   uint32
	Name string
	Bot  bool

	x, y, angle    float64
	hp             uint8
	alive          bool
	score          uint32
	respawnAt      float64
	protectedUntil float64
	speedUntil     float64
	rapidUntil     float64
	specialReadyAt float64
	nextFireAt     float64
	wasFiring      bool
	killer         string
	killerFaction  Faction

	input atomic.Pointer[Input]
	wake  chan struct{}
	done  chan struct{}
}

func newFighter(id uint32, name string, bot bool) *Fighter {
	return &Fighter{
		ID:   id,
		Name: name,
		Bot:  bot,
		wake: make(chan struct{}, 1),
		done: make(chan struct{}),
	}
}

// SetInput replaces the Gopher's controls; the next step applies them.
func (p *Fighter) SetInput(input Input) {
	p.input.Store(&input)
}

// Input returns the Gopher's latest controls.
func (p *Fighter) Input() Input {
	if input := p.input.Load(); input != nil {
		return *input
	}

	return Input{}
}

// wakeUp tells the Gopher's goroutine a step happened, dropping the signal if one is pending.
func (p *Fighter) wakeUp() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// flags returns the player record flags at the world time now.
func (p *Fighter) flags(now float64) uint8 {
	var flags uint8
	if !p.Bot {
		flags |= FlagHuman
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

	return flags
}

func (p *Fighter) record(now float64) Player {
	return Player{ID: p.ID, X: p.x, Y: p.y, Angle: p.angle, HP: p.hp, Flags: p.flags(now), Name: p.Name}
}

// CleanName trims a join name, drops control characters, cuts it to MaxNameBytes without splitting a
// character, and falls back to a placeholder name when nothing is left or the cut name is offensive.
// The cut comes first because it can turn a clean name into an offensive one.
func CleanName(name string) string {
	name = strings.TrimSpace(CutName(strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}

		return r
	}, name))))
	if name == "" || isOffensive(name) {
		return anonymousName
	}

	return name
}

// BotName names a bot from its ID, as protocol/PROTOCOL.md specifies.
func BotName(id uint32) string {
	if id&CrustaceanBit != 0 {
		return fmt.Sprintf("Ferris #%d", id&^CrustaceanBit)
	}

	return fmt.Sprintf("Gopher #%d", id)
}
