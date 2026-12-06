package arena

import (
	"math"
	"time"
)

// claimTimeout is how long a claim waits for the owner's pickup before it counts as refused.
const claimTimeout = 1.0

// peer is what this server knows about the Crustaceanz side while the link is up. The arena's
// lock guards it.
type peer struct {
	session   *session
	players   map[uint32]Player
	powerUps  []powerUp
	claims    map[uint8]float64
	outbox    []Event
	meter     *Meter
	scores    []LinkScore
	rttMillis float64
	// openedAt is when the latest session opened, so the dialer can tell a lasting one.
	openedAt time.Time
}

// linked reports whether the link is up. The caller holds a lock.
func (a *Arena) linked() bool {
	return a.peer.session != nil
}

// emit queues an event for the next link tick, or drops it while the link is down.
func (a *Arena) emit(e Event) {
	if a.linked() {
		a.peer.outbox = append(a.peer.outbox, e)
	}
}

// open starts a link session, replacing any other, and queues a spawn for every power-up of ours
// waiting to be picked up. The caller holds the write lock.
func (a *Arena) open(s *session) {
	if a.peer.session != nil {
		a.peer.session.close()
	}
	a.forget()
	a.peer.session, a.peer.openedAt = s, time.Now()
	for _, spot := range a.powerUps {
		if spot.waiting {
			a.emit(Event{Type: EventSpawn, PowerUpID: spot.id})
		}
	}
}

// drop ends session s if it is still the current one. The caller holds the write lock.
func (a *Arena) drop(s *session) {
	if a.peer.session != s {
		return
	}
	a.peer.session = nil
	a.forget()
}

// forget clears the other side's players, bullets, power-ups, and numbers.
func (a *Arena) forget() {
	a.peer.players = map[uint32]Player{}
	a.peer.claims = map[uint8]float64{}
	a.peer.outbox, a.peer.meter, a.peer.scores, a.peer.rttMillis = nil, nil, nil, 0
	for i := range a.peer.powerUps {
		a.peer.powerUps[i].waiting = false
	}
	kept := a.bullets[:0]
	for _, b := range a.bullets {
		if b.faction == factionOf(0) {
			kept = append(kept, b)
		}
	}
	clear(a.bullets[len(kept):])
	a.bullets = kept
}

// tickMessage encodes this step's link tick: every Gopher and the queued events. Events over the
// cap wait for the next tick. The caller holds the write lock.
func (a *Arena) tickMessage() []byte {
	t := LinkTick{Tick: a.tick, Players: make([]Player, 0, len(a.players))}
	for _, p := range a.players {
		t.Players = append(t.Players, p.record(a.now))
	}
	sent := min(len(a.peer.outbox), maxLinkTickEvents)
	t.Events = a.peer.outbox[:sent]
	data := AppendLinkTick(nil, &t)
	a.peer.outbox = append(a.peer.outbox[:0], a.peer.outbox[sent:]...)

	return data
}

// receive applies the other side's tick. The caller holds the write lock.
func (a *Arena) receive(t LinkTick) {
	a.peer.players = make(map[uint32]Player, len(t.Players))
	for _, p := range t.Players {
		if p.ID&CrustaceanBit != 0 {
			a.peer.players[p.ID] = p
		}
	}

	for _, e := range t.Events {
		switch e.Type {
		case EventBullet:
			if factionOf(e.ShooterID) == 1 {
				a.bullets = append(a.bullets, bullet{id: e.BulletID, shooter: e.ShooterID, faction: 1, x: e.X, y: e.Y, angle: e.Angle})
			}
		case EventClaim:
			a.grant(e.PowerUpID, e.PlayerID)
		case EventPickup:
			a.pickedUp(e.PowerUpID, e.PlayerID)
		case EventSpawn:
			if spot := a.remoteSpot(e.PowerUpID); spot != nil {
				spot.waiting = true
			}
		case EventHit:
			a.removeBullet(e.BulletID)
			a.award(e.ShooterID, hitPoints)
		case EventKill:
			a.award(e.ShooterID, killPoints)
		case EventSpecial:
		}
	}
}

// grant hands one of our power-ups to the first Crustacean that claims it.
func (a *Arena) grant(id uint8, player uint32) {
	for i := range a.powerUps {
		spot := &a.powerUps[i]
		if spot.id != id || !spot.waiting {
			continue
		}
		spot.waiting = false
		spot.respawnAt = a.now + powerUpRespawn
		a.emit(Event{Type: EventPickup, PowerUpID: id, PlayerID: player})
	}
}

// pickedUp applies the owner's answer to a claim: the effect when it was ours, nothing otherwise.
func (a *Arena) pickedUp(id uint8, player uint32) {
	spot := a.remoteSpot(id)
	if spot == nil {
		return
	}
	spot.waiting = false
	delete(a.peer.claims, id)
	if p, ok := a.players[player]; ok && p.alive {
		a.apply(p, spot.kind)
	}
}

// claim asks the owner for one of its power-ups, once until it answers.
func (a *Arena) claim(p *Fighter) {
	for i := range a.peer.powerUps {
		spot := &a.peer.powerUps[i]
		if !spot.waiting || math.Hypot(p.x-spot.x, p.y-spot.y) > playerRadius+powerUpRadius {
			continue
		}
		if _, pending := a.peer.claims[spot.id]; pending {
			continue
		}
		a.peer.claims[spot.id] = a.now + claimTimeout
		a.emit(Event{Type: EventClaim, PowerUpID: spot.id, PlayerID: p.ID})
	}
}

// expireClaims treats claims with no answer within claimTimeout as refused.
func (a *Arena) expireClaims() {
	for id, deadline := range a.peer.claims {
		if a.reached(deadline) {
			delete(a.peer.claims, id)
		}
	}
}

func (a *Arena) remoteSpot(id uint8) *powerUp {
	for i := range a.peer.powerUps {
		if a.peer.powerUps[i].id == id {
			return &a.peer.powerUps[i]
		}
	}

	return nil
}

func (a *Arena) removeBullet(id uint32) {
	for i, b := range a.bullets {
		if b.id == id {
			a.bullets = append(a.bullets[:i], a.bullets[i+1:]...)

			return
		}
	}
}

// remoteHumans counts the humans on the other side from their records' flags.
func (a *Arena) remoteHumans() int {
	n := 0
	for _, p := range a.peer.players {
		if p.Flags&FlagHuman != 0 {
			n++
		}
	}

	return n
}
