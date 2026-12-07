// Package arena runs the Gopherz side of the Burrow & Borrow arena: this server simulates every
// Gopher, human or bot, while a tick steps the world 20 times a second.
package arena

import (
	"errors"
	"math"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// Game rules for v1, shared with the Crustaceanz server.
const (
	TickRate = 20

	playerRadius    = 20.0
	playerSpeed     = 260.0
	maxHP           = 100
	respawnDelay    = 3.0
	spawnProtection = 2.0

	bulletSpeed   = 900.0
	bulletRange   = 900.0
	bulletDamage  = 20
	fireInterval  = 0.25
	rapidInterval = 0.125

	hitPoints  = 1
	killPoints = 10

	specialCooldown = 15.0
	burstBullets    = 12

	powerUpRadius  = 15.0
	powerUpEffect  = 8.0
	powerUpRespawn = 20.0
	speedBoost     = 1.4

	// timeSlack absorbs float drift when comparing the world clock with a deadline.
	timeSlack = 1e-6
	// maxStep caps one step after a stall at one tick's worth, so nobody moves farther than the
	// thinnest wall (60 units) in a step, even with Speed.
	maxStep = 1.0 / TickRate
)

// ErrFull is returned by Join when the arena already holds its maximum number of humans.
var ErrFull = errors.New("arena: full")

// ErrNoName is returned by Join when nothing usable is left of the name: it is blank or offensive.
var ErrNoName = errors.New("arena: no name")

// Config sizes the arena.
type Config struct {
	// BotsPerSide is the headcount bots keep Gopherz at. Humans on either side push it higher.
	BotsPerSide int
	// MaxPlayers caps the humans connected at once.
	MaxPlayers int
	// MaxPerAddress caps the sockets one IP address may hold at once.
	MaxPerAddress int
	// Record, when set, gets every named human's session score on both factions once a second,
	// for the hall of fame.
	Record func(Leader)
}

// Arena is the Gopherz world. Step moves it forward; player and bot goroutines read it between steps.
type Arena struct {
	config  Config
	world   Map
	started time.Time

	mu         sync.RWMutex
	now        float64
	tick       uint32
	steppedAt  time.Time
	players    map[uint32]*Fighter
	bullets    []bullet
	powerUps   []powerUp
	nextID     uint32
	nextBullet uint32

	peer   peer
	dialer dialer

	humans  atomic.Int32
	meter   meter
	sockets sockets
}

type bullet struct {
	id, shooter uint32
	faction     uint8
	x, y, angle float64
	traveled    float64
}

// powerUp is a power-up spot on the map. Gopherz owns the even IDs and Crustaceanz the odd ones.
type powerUp struct {
	id        uint8
	kind      uint8
	x, y      float64
	waiting   bool
	respawnAt float64
}

// New creates the arena from the shared map. Bots arrive on the first step.
func New(config Config) *Arena {
	world, err := LoadMap()
	if err != nil {
		panic("arena: protocol/map.json is invalid: " + err.Error())
	}

	a := &Arena{
		config:  config,
		world:   world,
		started: time.Now(),
		players: make(map[uint32]*Fighter),
		sockets: sockets{byAddress: make(map[string]int)},
	}
	a.meter.measuredAt, a.meter.cpuTime = a.started, processCPUTime()

	for _, spot := range world.PowerUps {
		p := powerUp{id: spot.ID, kind: powerUpKind(spot.Kind), x: spot.X, y: spot.Y, waiting: spot.ID%2 == 0}
		if spot.ID%2 == 0 {
			a.powerUps = append(a.powerUps, p)
		} else {
			a.peer.powerUps = append(a.peer.powerUps, p)
		}
	}
	a.forget()

	return a
}

// Join adds a human Gopher at the faction's spawn zone.
func (a *Arena) Join(name string) (*Fighter, error) {
	name = CleanName(name)
	if name == "" {
		return nil, ErrNoName
	}
	if int(a.humans.Add(1)) > a.config.MaxPlayers {
		a.humans.Add(-1)

		return nil, ErrFull
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	p := a.add(name, false)

	return p, nil
}

// Leave removes a human Gopher.
func (a *Arena) Leave(p *Fighter) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if _, ok := a.players[p.ID]; !ok {
		return
	}
	a.remove(p)
	a.humans.Add(-1)
}

// Close stops every bot goroutine, every player's stream, and the link.
func (a *Arena) Close() {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.peer.session != nil {
		a.peer.session.close()
	}
	for _, p := range a.players {
		if !p.Bot {
			a.humans.Add(-1)
		}
		a.remove(p)
	}
}

// Step moves the world forward by the time since the previous step, then wakes every
// player's and bot's goroutine.
func (a *Arena) Step() {
	started := time.Now()

	a.mu.Lock()
	dt := 1.0 / TickRate
	if !a.steppedAt.IsZero() {
		dt = started.Sub(a.steppedAt).Seconds()
	}
	a.steppedAt = started
	a.advance(dt)
	if a.linked() {
		a.peer.session.send(websocket.MessageBinary, a.tickMessage())
	}
	for _, p := range a.players {
		p.wakeUp()
	}
	a.mu.Unlock()

	a.meter.step(time.Since(started))
}

// advance runs one step of the simulation. The caller holds the write lock.
func (a *Arena) advance(dt float64) {
	dt = min(dt, maxStep)
	a.tick++
	a.now += dt
	a.populate()
	a.expireClaims()

	for _, p := range a.players {
		a.update(p, dt)
	}
	a.moveBullets(dt)

	for i := range a.powerUps {
		spot := &a.powerUps[i]
		if !spot.waiting && a.reached(spot.respawnAt) {
			spot.waiting = true
			a.emit(Event{Type: EventSpawn, PowerUpID: spot.id})
		}
	}
}

// update respawns, moves, and arms one Gopher.
func (a *Arena) update(p *Fighter, dt float64) {
	if !p.alive {
		if a.reached(p.respawnAt) {
			a.respawn(p)
		}

		return
	}

	input := p.Input()
	if input.MovePower > 0 {
		speed := playerSpeed * float64(input.MovePower) / 255
		if active(a.now, p.speedUntil) {
			speed *= speedBoost
		}
		p.x, p.y = a.world.push(p.x+math.Cos(input.MoveAngle)*speed*dt, p.y+math.Sin(input.MoveAngle)*speed*dt, playerRadius)
	}
	p.angle = input.AimAngle

	if !p.Bot {
		a.pickUp(p)
		a.claim(p)
	}
	a.fire(p, input.Fire)
	if input.Special && a.reached(p.specialReadyAt) {
		p.specialReadyAt = a.now + specialCooldown
		a.emit(Event{Type: EventSpecial, PlayerID: p.ID})
		for i := range burstBullets {
			angle := p.angle + float64(i)*2*math.Pi/burstBullets
			a.spawnBullet(p.ID, p.x+math.Cos(angle)*playerRadius, p.y+math.Sin(angle)*playerRadius, angle)
		}
	}
}

// fire shoots while the trigger is held. Holding it keeps the schedule, so Rapid Fire averages
// one shot per 125 ms even though ticks come every 50 ms.
func (a *Arena) fire(p *Fighter, held bool) {
	defer func() { p.wasFiring = held }()
	if !held || !a.reached(p.nextFireAt) {
		return
	}

	interval := fireInterval
	if active(a.now, p.rapidUntil) {
		interval = rapidInterval
	}
	base := p.nextFireAt
	if !p.wasFiring {
		base = a.now
	}
	p.nextFireAt = base + interval
	a.spawnBullet(p.ID, p.x+math.Cos(p.angle)*playerRadius, p.y+math.Sin(p.angle)*playerRadius, p.angle)
}

func (a *Arena) pickUp(p *Fighter) {
	for i := range a.powerUps {
		spot := &a.powerUps[i]
		if !spot.waiting || math.Hypot(p.x-spot.x, p.y-spot.y) > playerRadius+powerUpRadius {
			continue
		}
		spot.waiting = false
		spot.respawnAt = a.now + powerUpRespawn
		a.apply(p, spot.kind)
		a.emit(Event{Type: EventPickup, PowerUpID: spot.id, PlayerID: p.ID})
	}
}

func (a *Arena) apply(p *Fighter, kind uint8) {
	if kind == powerUpSpeed {
		p.speedUntil = a.now + powerUpEffect
	} else {
		p.rapidUntil = a.now + powerUpEffect
	}
}

// spawnBullet adds a bullet; its faction comes from the shooter's ID. A Gopher's bullet goes to the
// peer too, which decides its hits on Crustaceanz. The caller holds the write lock.
func (a *Arena) spawnBullet(shooter uint32, x, y, angle float64) {
	a.nextBullet++
	b := bullet{id: a.nextBullet | shooter&CrustaceanBit, shooter: shooter, faction: factionOf(shooter), x: x, y: y, angle: angle}
	a.bullets = append(a.bullets, b)
	if b.faction == factionOf(0) {
		a.emit(Event{Type: EventBullet, BulletID: b.id, ShooterID: shooter, X: x, Y: y, Angle: angle})
	}
}

// moveBullets flies every bullet one step. A bullet stops at the first obstacle, at the arena's
// edge, or at its range, and this server decides hits on its own Gophers only.
func (a *Arena) moveBullets(dt float64) {
	kept := a.bullets[:0]
	for _, b := range a.bullets {
		step := min(bulletSpeed*dt, bulletRange-b.traveled)
		dx, dy := math.Cos(b.angle)*step, math.Sin(b.angle)*step
		stop := a.world.trace(b.x, b.y, dx, dy)

		if victim := a.target(b, dx, dy, stop); victim != nil {
			a.hit(b, victim)
			continue
		}
		if stop <= 1 {
			continue
		}

		b.x, b.y, b.traveled = b.x+dx, b.y+dy, b.traveled+step
		if b.traveled < bulletRange-timeSlack {
			kept = append(kept, b)
		}
	}
	clear(a.bullets[len(kept):])
	a.bullets = kept
}

// target finds the first Gopher the bullet's path touches before stop. Only Crustacean bullets hit
// here: the Crustaceanz server decides hits on its own players. Shielded and protected Gophers let
// bullets pass.
func (a *Arena) target(b bullet, dx, dy, stop float64) *Fighter {
	var victim *Fighter
	stop = min(stop, 1)
	for _, p := range a.players {
		if !p.alive || factionOf(p.ID) == b.faction || p.flags(a.now)&(FlagShield|FlagProtected) != 0 {
			continue
		}
		if t := segmentCircle(b.x, b.y, dx, dy, p.x, p.y, playerRadius); t <= stop {
			victim, stop = p, t
		}
	}

	return victim
}

// hit damages one of our Gophers and tells the shooter's server, which awards the points.
func (a *Arena) hit(b bullet, victim *Fighter) {
	victim.hp = max(victim.hp-bulletDamage, 0)
	a.emit(Event{Type: EventHit, BulletID: b.id, ShooterID: b.shooter, VictimID: victim.ID})
	if victim.hp > 0 {
		return
	}

	victim.alive = false
	victim.respawnAt = a.now + respawnDelay
	victim.killer, victim.killerFaction = a.nameOf(b.shooter), factionName(b.faction)
	a.emit(Event{Type: EventKill, ShooterID: b.shooter, VictimID: victim.ID})
}

func (a *Arena) award(shooter uint32, points uint32) {
	if p, ok := a.players[shooter]; ok {
		p.score += points
	}
}

// reached reports whether the world clock has passed a deadline.
func (a *Arena) reached(deadline float64) bool {
	return a.now >= deadline-timeSlack
}

func active(now, until float64) bool {
	return now < until-timeSlack
}

// populate keeps Gopherz at max(BotsPerSide, humans on either side): bots join while humans are few,
// leave as humans arrive, and match a crowded other side.
func (a *Arena) populate() {
	bots, humans := a.count(true), a.count(false)
	want := max(a.config.BotsPerSide, humans, a.remoteHumans()) - humans

	for ; bots < want; bots++ {
		go a.runBot(a.add("", true))
	}
	for _, p := range a.players {
		if bots <= want {
			break
		}
		if p.Bot {
			a.remove(p)
			bots--
		}
	}
}

func (a *Arena) count(bots bool) int {
	n := 0
	for _, p := range a.players {
		if p.Bot == bots {
			n++
		}
	}

	return n
}

func (a *Arena) add(name string, bot bool) *Fighter {
	a.nextID++
	p := newFighter(a.nextID, name, bot)
	a.players[p.ID] = p
	a.respawn(p)

	return p
}

func (a *Arena) remove(p *Fighter) {
	p.alive = false
	delete(a.players, p.ID)
	close(p.done)
}

// respawn puts a Gopher back in the spawn zone with full health and spawn protection.
func (a *Arena) respawn(p *Fighter) {
	zone := a.world.Spawns[string(FactionGopherz)]
	p.x = zone.X + playerRadius + rand.Float64()*(zone.W-2*playerRadius)
	p.y = zone.Y + playerRadius + rand.Float64()*(zone.H-2*playerRadius)
	p.hp = maxHP
	p.alive = true
	p.protectedUntil = a.now + spawnProtection
	// A trigger held through death must not replay the shots missed while dead.
	p.wasFiring, p.nextFireAt = false, a.now
}

// nameOf names a shooter for death notices. The caller holds a lock.
func (a *Arena) nameOf(id uint32) string {
	if p, ok := a.players[id]; ok && !p.Bot {
		return p.Name
	}
	if p, ok := a.peer.players[id]; ok && p.Flags&FlagHuman != 0 {
		return p.Name
	}

	return BotName(id)
}

func factionOf(id uint32) uint8 {
	return uint8(id >> 31)
}

func factionName(faction uint8) Faction {
	if faction == 1 {
		return FactionCrustaceanz
	}

	return FactionGopherz
}
