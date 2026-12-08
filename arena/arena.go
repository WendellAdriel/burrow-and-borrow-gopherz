// Package arena runs the Gopherz side of Burrow & Borrow's Total War: this server simulates every
// Gopher troop, each a goroutine, while a tick steps the battlefield 20 times a second.
package arena

import (
	"errors"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// War rules, shared with the Crustaceanz server.
const (
	TickRate = 20

	spawnProtection = 2.0

	bulletSpeed = 900.0

	specialCooldown = 15.0
	burstBullets    = 12
	// burstSpread is the fan, in radians, Goroutine Burst fires around the aim.
	burstSpread = math.Pi / 3

	powerUpRadius  = 15.0
	powerUpEffect  = 8.0
	powerUpRespawn = 20.0
	speedBoost     = 1.4

	medkitHeal       = 50
	overshieldPoints = 40
	rallyRange       = 400.0
	rallyEffect      = 4.0
	// bounceGap is how far off a surface a ricochet bullet starts again, so it doesn't meet the same
	// surface at once.
	bounceGap = 0.5

	// timeSlack absorbs float drift when comparing the world clock with a deadline.
	timeSlack = 1e-6
	// maxStep caps one step after a stall at one tick's worth, so nobody moves farther than the
	// thinnest wall (60 units) in a step, even with Speed.
	maxStep = 1.0 / TickRate
)

var (
	// ErrFull is returned by Reinforce when Gopherz already has its maximum of troops alive.
	ErrFull = errors.New("arena: the side is full")
	// ErrClassFull is returned by Reinforce when Gopherz already has maxHeavies Heavies alive.
	ErrClassFull = errors.New("arena: the side has its most heavies")
)

// WaitError is returned by Reinforce when the address added a troop of the class less than the
// class's wait ago.
type WaitError struct {
	RetryAfter time.Duration
}

func (e *WaitError) Error() string {
	return "arena: wait before adding another troop of this class, retry in " + e.RetryAfter.String()
}

// adder is an address adding troops of one class.
type adder struct {
	address string
	class   uint8
}

// Config sizes the war.
type Config struct {
	// BaseTroops is how many troops Gopherz always keeps alive.
	BaseTroops int
	// MaxTroops caps the troops alive at once; viewers add reinforcements up to it.
	MaxTroops int
	// MaxPerAddress caps the viewer sockets one IP address may hold at once.
	MaxPerAddress int
	// MaxViewers caps the viewer sockets open at once.
	MaxViewers int
	// Now is the wall clock that decides the hourly battles; nil means time.Now.
	Now func() time.Time
}

// Arena is the Gopherz battlefield. Step moves it forward; troop and viewer goroutines read it
// between steps.
type Arena struct {
	config Config
	world  Map
	// process names this run of the server, so the peer can tell a restart.
	process string

	mu        sync.RWMutex
	now       float64
	tick      uint32
	steppedAt time.Time
	troops    map[uint32]*Fighter
	// targets is the grid of living Gophers, rebuilt every step and kept to reuse its slices.
	targets    [][]*Fighter
	bullets    []bullet
	powerUps   []powerUp
	nextID     uint32
	nextBullet uint32
	battle     battle
	viewers    map[*viewer]struct{}
	// added is when each address last added a troop of each class, kept for the class's wait.
	added map[adder]time.Time
	// saved is the running battle's latest checkpoint, until TakeRecords hands it out.
	saved *Record
	// endings are the battles that ended, each until Crustaceanz's final stats come or finalWait
	// passes and TakeRecords hands it out.
	endings []*ending

	peer   peer
	dialer dialer

	meter   meter
	sockets sockets
}

type bullet struct {
	id, shooter uint32
	faction     uint8
	// class is the shooter's, which sets the bullet's range and damage.
	class uint8
	// flags are the shooter's when it fired, for Damage and Ricochet.
	flags       uint8
	x, y, angle float64
	traveled    float64
	bounced     bool
}

// powerUp is a power-up spot on the map, or an airdrop crate. Gopherz owns the even IDs and
// Crustaceanz the odd ones.
type powerUp struct {
	id        uint8
	kind      uint8
	x, y      float64
	waiting   bool
	respawnAt float64
}

// New creates the battlefield on the arena of the running hour. Troops arrive on the first step.
func New(config Config) *Arena {
	if config.Now == nil {
		config.Now = time.Now
	}

	a := &Arena{
		config:  config,
		troops:  make(map[uint32]*Fighter),
		viewers: make(map[*viewer]struct{}),
		added:   make(map[adder]time.Time),
		sockets: sockets{byAddress: make(map[string]int)},
	}
	a.meter.measuredAt, a.meter.cpuTime = time.Now(), processCPUTime()
	a.process = strconv.FormatUint(rand.Uint64(), 16)
	a.battle = newBattle(a.hour())
	if err := a.load(ArenaFor(a.battle.id)); err != nil {
		panic("arena: protocol/maps is invalid: " + err.Error())
	}
	a.forget()

	return a
}

// load makes the arena's map the battlefield, with every power-up spot waiting: ours, and the
// peer's while the link is up, since its battle starts the same way. The caller holds the write
// lock.
func (a *Arena) load(arena string) error {
	world, err := LoadMap(arena)
	if err != nil {
		return err
	}
	a.world = world
	a.powerUps, a.peer.powerUps = a.powerUps[:0], a.peer.powerUps[:0]
	for _, spot := range world.PowerUps {
		p := powerUp{id: spot.ID, kind: powerUpKinds[spot.Kind], x: spot.X, y: spot.Y, waiting: true}
		if spot.ID%2 == 0 {
			a.powerUps = append(a.powerUps, p)
		} else {
			p.waiting = a.linked()
			a.peer.powerUps = append(a.peer.powerUps, p)
		}
	}
	a.powerUps = append(a.powerUps, powerUp{id: airdropGopherz, respawnAt: math.Inf(1)})
	a.peer.powerUps = append(a.peer.powerUps, powerUp{id: airdropCrustaceanz, respawnAt: math.Inf(1)})

	return nil
}

// Close stops every troop goroutine and the link.
func (a *Arena) Close() {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.peer.session != nil {
		a.peer.session.close()
	}
	for _, p := range a.troops {
		a.remove(p)
	}
}

// Step moves the battlefield forward by the time since the previous step, then wakes every troop's
// goroutine, and every other step every viewer's.
func (a *Arena) Step() {
	started := time.Now()

	a.mu.Lock()
	dt := 1.0 / TickRate
	if !a.steppedAt.IsZero() {
		dt = started.Sub(a.steppedAt).Seconds()
	}
	a.steppedAt = started
	if hour := a.hour(); hour != a.battle.id {
		a.endBattle(hour)
	}
	a.advance(dt)
	if a.linked() {
		a.peer.session.send(websocket.MessageBinary, a.tickMessage())
	}
	for _, p := range a.troops {
		p.wakeUp()
	}
	if a.tick%(TickRate/frameRate) == 0 {
		for v := range a.viewers {
			v.wakeUp()
		}
	}
	a.mu.Unlock()

	a.meter.step(time.Since(started))
}

// Reinforce adds a troop of the class to Gopherz for a viewer at address. It fails with a
// *WaitError when the address added one of the class less than the class's wait ago, with ErrFull
// when the side is at its cap, and with ErrClassFull for a Heavy past maxHeavies. A refused add
// starts no wait.
func (a *Arena) Reinforce(address string, class uint8) (Troop, error) {
	now := a.config.Now()
	a.mu.Lock()
	defer a.mu.Unlock()

	key := adder{address: address, class: class}
	if wait, since := classOf(class).Wait, now.Sub(a.added[key]); since < wait {
		return Troop{}, &WaitError{RetryAfter: wait - since}
	}
	if a.alive() >= a.config.MaxTroops {
		return Troop{}, ErrFull
	}
	if class == ClassHeavy && a.aliveOf(ClassHeavy) >= maxHeavies {
		return Troop{}, ErrClassFull
	}
	for other, at := range a.added {
		if now.Sub(at) >= classOf(other.class).Wait {
			delete(a.added, other)
		}
	}
	a.added[key] = now

	return a.add(class, true).record(a.now), nil
}

func (a *Arena) aliveOf(class uint8) int {
	n := 0
	for _, p := range a.troops {
		if p.alive && p.Class == class {
			n++
		}
	}

	return n
}

// MaxTroops is the cap on Gopherz troops alive at once.
func (a *Arena) MaxTroops() int {
	return a.config.MaxTroops
}

// hour is the battle that should be running now: the start of the current UTC hour.
func (a *Arena) hour() int64 {
	return a.config.Now().UTC().Truncate(time.Hour).Unix()
}

// advance runs one step of the simulation. The caller holds the write lock.
func (a *Arena) advance(dt float64) {
	dt = min(dt, maxStep)
	a.tick++
	a.now += dt
	a.bury()
	a.populate()
	a.airdrop()
	a.expireClaims()
	for id, until := range a.battle.bursts {
		if a.reached(until) {
			delete(a.battle.bursts, id)
		}
	}

	// Rally banners speed allies once every troop has moved, the same as Crustaceanz.
	var rallies []*Fighter
	for _, p := range a.troops {
		if a.update(p, dt) {
			rallies = append(rallies, p)
		}
	}
	for _, p := range rallies {
		a.rally(p)
	}
	a.heal(dt)
	a.moveBullets(dt)

	for i := range a.powerUps {
		spot := &a.powerUps[i]
		if !spot.waiting && a.reached(spot.respawnAt) {
			spot.waiting = true
			a.emit(Event{Type: EventSpawn, PowerUpID: spot.id})
		}
	}
}

// update moves and arms one living troop, and reports whether it picked up a rally banner.
func (a *Arena) update(p *Fighter, dt float64) bool {
	if !p.alive {
		return false
	}

	class := classOf(p.Class)
	input := p.Input()
	speed := class.Speed * float64(input.MovePower) / 255
	if active(a.now, p.speedUntil) {
		speed *= speedBoost
	}
	zone := a.world.zoneAt(p.x, p.y)
	if zone == zoneWater {
		speed *= waterSlow
	}
	wantX, wantY := math.Cos(input.MoveAngle)*speed, math.Sin(input.MoveAngle)*speed
	if zone == zoneIce {
		grip := min(iceGrip*dt, 1)
		p.vx, p.vy = p.vx+(wantX-p.vx)*grip, p.vy+(wantY-p.vy)*grip
	} else {
		p.vx, p.vy = wantX, wantY
	}
	if p.vx != 0 || p.vy != 0 {
		fromX, fromY := p.x, p.y
		p.x, p.y = a.world.push(p.x+p.vx*dt, p.y+p.vy*dt, class.Radius)
		// On ice a wall takes the speed it stops, so the troop slides along it instead of pressing on.
		if zone == zoneIce && dt > 0 {
			p.vx, p.vy = (p.x-fromX)/dt, (p.y-fromY)/dt
		}
	}
	p.angle = input.AimAngle

	rallied := a.pickUp(p)
	a.claim(p)
	a.fire(p, input.Fire)
	if input.Special && a.reached(p.specialReadyAt) {
		p.specialReadyAt = a.now + specialCooldown
		a.battle.totals.Specials++
		a.emit(Event{Type: EventSpecial, TroopID: p.ID})
		for i := range burstBullets {
			angle := p.angle - burstSpread/2 + float64(i)*burstSpread/(burstBullets-1)
			a.spawnBullet(p, p.x+math.Cos(angle)*class.Radius, p.y+math.Sin(angle)*class.Radius, angle, true)
		}
	}

	return rallied
}

// fire shoots while the trigger is held. Holding it keeps the schedule, so Rapid Fire averages
// one shot per 125 ms even though ticks come every 50 ms.
func (a *Arena) fire(p *Fighter, held bool) {
	defer func() { p.wasFiring = held }()
	if !held || !a.reached(p.nextFireAt) {
		return
	}

	class := classOf(p.Class)
	interval := class.FireInterval
	if active(a.now, p.rapidUntil) {
		interval /= 2
	}
	base := p.nextFireAt
	if !p.wasFiring {
		base = a.now
	}
	p.nextFireAt = base + interval
	a.spawnBullet(p, p.x+math.Cos(p.angle)*class.Radius, p.y+math.Sin(p.angle)*class.Radius, p.angle, false)
}

// pickUp takes our power-ups the troop touches, and reports whether one was a rally banner.
func (a *Arena) pickUp(p *Fighter) bool {
	rallied := false
	for i := range a.powerUps {
		spot := &a.powerUps[i]
		if !spot.waiting || math.Hypot(p.x-spot.x, p.y-spot.y) > classOf(p.Class).Radius+powerUpRadius {
			continue
		}
		spot.take(a.now)
		a.apply(p, spot.kind)
		rallied = rallied || spot.kind == powerUpRally
		a.emit(Event{Type: EventPickup, PowerUpID: spot.id, TroopID: p.ID})
	}

	return rallied
}

func (a *Arena) apply(p *Fighter, kind uint8) {
	a.battle.totals.PowerUps++
	switch kind {
	case powerUpSpeed:
		p.speedUntil = a.now + powerUpEffect
	case powerUpRapid:
		p.rapidUntil = a.now + powerUpEffect
	case powerUpMedkit:
		p.hp = min(p.hp+min(medkitHeal, math.MaxUint8-p.hp), classOf(p.Class).HP)
	case powerUpDamage:
		p.damageUntil = a.now + powerUpEffect
	case powerUpRicochet:
		p.ricochetUntil = a.now + powerUpEffect
	case powerUpOvershield:
		p.overshield = overshieldPoints
	}
}

// rally gives Speed for rallyEffect to the rally banner's bearer and every living ally within
// rallyRange of it, keeping a longer Speed already running.
func (a *Arena) rally(p *Fighter) {
	for _, ally := range a.troops {
		if ally.alive && math.Hypot(ally.x-p.x, ally.y-p.y) <= rallyRange {
			ally.speedUntil = max(ally.speedUntil, a.now+rallyEffect)
		}
	}
}

// take marks a power-up picked up. A spot comes back after powerUpRespawn and a crate never does.
func (s *powerUp) take(now float64) {
	s.waiting = false
	if s.id < airdropGopherz {
		s.respawnAt = now + powerUpRespawn
	}
}

// spawnBullet fires one of our troops' bullets and sends it to the peer, which decides its hits on
// Crustaceanz. A Goroutine Burst bullet flies as a Grunt's whatever the shooter's class, so a
// Sniper or Heavy burst is no stronger than a Grunt's. The caller holds the write lock.
func (a *Arena) spawnBullet(p *Fighter, x, y, angle float64, burst bool) {
	a.nextBullet++
	flags := p.flags(a.now)
	class := p.Class
	if burst {
		class = ClassGrunt
		a.battle.bursts[a.nextBullet] = a.now + burstMemory
	}
	a.bullets = append(a.bullets, bullet{id: a.nextBullet, shooter: p.ID, class: class, flags: flags, x: x, y: y, angle: angle})
	a.battle.totals.Shots++
	a.emit(Event{Type: EventBullet, BulletID: a.nextBullet, ShooterID: p.ID, X: x, Y: y, Angle: angle, Class: class, Flags: flags})
}

// moveBullets flies every bullet one step. A bullet stops at the first obstacle or the arena's
// edge, a Ricochet bullet at the second, or at its range. This server decides hits on its own
// Gophers only.
func (a *Arena) moveBullets(dt float64) {
	targets := a.grid()
	kept := a.bullets[:0]
	for _, b := range a.bullets {
		reach := classOf(b.class).Range
		step := min(bulletSpeed*dt, reach-b.traveled)
		dx, dy := math.Cos(b.angle)*step, math.Sin(b.angle)*step
		stop, nx, ny := a.world.trace(b.x, b.y, dx, dy)

		if victim := a.target(targets, b, dx, dy, stop); victim != nil {
			a.hit(b, victim)
			continue
		}
		if stop <= 1 {
			if b.flags&FlagRicochet != 0 && !b.bounced && stop > 0 {
				kept = append(kept, b.bounce(step, stop, nx, ny))
			}
			continue
		}

		b.x, b.y, b.traveled = b.x+dx, b.y+dy, b.traveled+step
		if b.traveled < reach-timeSlack {
			kept = append(kept, b)
		}
	}
	clear(a.bullets[len(kept):])
	a.bullets = kept
}

// bounce moves a Ricochet bullet to where it met a surface with normal (nx, ny), a fraction stop of
// this step's length step, and turns it to the mirrored angle.
func (b bullet) bounce(step, stop, nx, ny float64) bullet {
	cos, sin := math.Cos(b.angle), math.Sin(b.angle)
	b.x += cos*step*stop + nx*bounceGap
	b.y += sin*step*stop + ny*bounceGap
	b.traveled += step * stop
	dot := cos*nx + sin*ny
	b.angle = math.Atan2(sin-2*dot*ny, cos-2*dot*nx)
	b.bounced = true

	return b
}

// hit damages one of our Gophers and tells the shooter's server, which counts the hit and the kill.
// An overshield takes the damage first.
func (a *Arena) hit(b bullet, victim *Fighter) {
	damage := classOf(b.class).Damage
	if b.flags&FlagDamage != 0 {
		damage *= 2
	}
	absorbed := min(victim.overshield, damage)
	victim.overshield -= absorbed
	victim.hp -= min(victim.hp, damage-absorbed)
	a.emit(Event{Type: EventHit, BulletID: b.id, ShooterID: b.shooter, VictimID: victim.ID})
	if victim.hp > 0 {
		return
	}

	victim.alive = false
	a.died(victim)
	a.emit(Event{Type: EventKill, BulletID: b.id, ShooterID: b.shooter, VictimID: victim.ID})
}

// reached reports whether the world clock has passed a deadline.
func (a *Arena) reached(deadline float64) bool {
	return a.now >= deadline-timeSlack
}

func active(now, until float64) bool {
	return now < until-timeSlack
}

// bury removes the troops that died in the previous step; the link tick listed them dead once.
func (a *Arena) bury() {
	for _, p := range a.troops {
		if !p.alive {
			a.remove(p)
		}
	}
}

// populate tops Gopherz up to its base troops. The dead never come back, but new troops replace
// them while the side is short.
func (a *Arena) populate() {
	for alive := a.alive(); alive < a.config.BaseTroops; alive++ {
		a.add(baseRotation[a.battle.based%len(baseRotation)], false)
		a.battle.based++
	}
}

func (a *Arena) alive() int {
	n := 0
	for _, p := range a.troops {
		if p.alive {
			n++
		}
	}

	return n
}

// add puts a new troop of the class in the Gopherz spawn zone with spawn protection and starts its
// goroutine.
func (a *Arena) add(class uint8, reinforcement bool) *Fighter {
	a.nextID++
	p := newFighter(a.nextID, reinforcement)
	p.Class = class
	radius := classOf(class).Radius
	zone := a.world.Spawns[string(FactionGopherz)]
	p.x = zone.X + radius + rand.Float64()*(zone.W-2*radius)
	p.y = zone.Y + radius + rand.Float64()*(zone.H-2*radius)
	p.hp, p.alive, p.bornAt = classOf(class).HP, true, a.now
	p.protectedUntil, p.nextFireAt = a.now+spawnProtection, a.now
	a.troops[p.ID] = p
	a.battle.fielded(p)
	a.battle.totals.PeakAlive = max(a.battle.totals.PeakAlive, a.alive())
	go a.runBot(p)

	return p
}

func (a *Arena) remove(p *Fighter) {
	p.alive = false
	delete(a.troops, p.ID)
	close(p.done)
}

// endBattle closes the running battle, tells the peer its final totals, and starts the next one
// with fresh troops. The caller holds the write lock.
func (a *Arena) endBattle(next int64) {
	if a.linked() {
		for _, p := range a.troops {
			if p.alive {
				a.checkVeteran(p)
			}
		}
		a.peer.session.send(websocket.MessageText, mustJSON(a.linkStats(true)))
	}
	e := &ending{
		id: a.battle.id, ours: a.ours(), timeline: a.battle.timeline, reports: a.peer.reports,
		linked: a.linked(), deadline: a.config.Now().Add(finalWait),
	}
	e.heard = e.reports.byProcess[e.reports.latest].Final
	a.endings, a.saved = append(a.endings, e), nil
	for _, p := range a.troops {
		a.remove(p)
	}
	clear(a.bullets)
	a.bullets = a.bullets[:0]
	a.battle = newBattle(next)
	a.peer.reports = reports{}
	if err := a.load(ArenaFor(next)); err != nil {
		panic("arena: protocol/maps is invalid: " + err.Error())
	}
}

func factionOf(id uint32) uint8 {
	return uint8(id >> 31)
}

// heal lets every living Medic heal the other living Gophers within healRange. A troop near several
// Medics still heals at one Medic's rate. The caller holds the write lock.
func (a *Arena) heal(dt float64) {
	var medics []*Fighter
	for _, p := range a.troops {
		if p.alive && p.Class == ClassMedic {
			medics = append(medics, p)
		}
	}
	if len(medics) == 0 {
		return
	}

	for _, p := range a.troops {
		top := classOf(p.Class).HP
		if !p.alive || p.hp >= top {
			p.healCarry = 0

			continue
		}
		if !slices.ContainsFunc(medics, func(m *Fighter) bool { return m != p && math.Hypot(m.x-p.x, m.y-p.y) <= healRange }) {
			continue
		}
		p.healCarry += healRate * dt
		whole := math.Floor(p.healCarry + timeSlack)
		p.healCarry -= whole
		p.hp = uint8(min(float64(p.hp)+whole, float64(top)))
	}
}
