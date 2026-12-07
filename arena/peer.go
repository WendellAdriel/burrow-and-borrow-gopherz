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
	session  *session
	troops   map[uint32]Troop
	powerUps []powerUp
	claims   map[uint8]float64
	outbox   []Event
	// pendingCrate is a spawn for Crustaceanz's crate that came before its drop landed here.
	pendingCrate bool
	// reports are Crustaceanz's stats on the running battle. They outlive a dropped link, so the
	// battle keeps the totals last heard.
	reports   reports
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

// forget clears the other side's troops, bullets, power-ups, and link numbers.
func (a *Arena) forget() {
	a.peer.troops = map[uint32]Troop{}
	a.peer.claims = map[uint8]float64{}
	a.peer.pendingCrate = false
	a.peer.outbox, a.peer.rttMillis = nil, 0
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
	t := LinkTick{Tick: a.tick, Troops: make([]Troop, 0, len(a.troops))}
	for _, p := range a.troops {
		t.Troops = append(t.Troops, p.record(a.now))
	}
	sent := min(len(a.peer.outbox), maxLinkTickEvents)
	t.Events = a.peer.outbox[:sent]
	data := AppendLinkTick(nil, &t)
	a.peer.outbox = append(a.peer.outbox[:0], a.peer.outbox[sent:]...)

	return data
}

// receive applies the other side's tick. The caller holds the write lock.
func (a *Arena) receive(t LinkTick) {
	a.peer.troops = make(map[uint32]Troop, len(t.Troops))
	for _, p := range t.Troops {
		if p.ID&CrustaceanBit != 0 {
			a.peer.troops[p.ID] = p
		}
	}

	for _, e := range t.Events {
		switch e.Type {
		case EventBullet:
			if factionOf(e.ShooterID) == 1 {
				a.bullets = append(a.bullets, bullet{id: e.BulletID, shooter: e.ShooterID, faction: 1, class: e.Class, flags: e.Flags, x: e.X, y: e.Y, angle: e.Angle})
			}
		case EventClaim:
			a.grant(e.PowerUpID, e.TroopID)
		case EventPickup:
			a.pickedUp(e.PowerUpID, e.TroopID)
		case EventSpawn:
			if e.PowerUpID == airdropCrustaceanz {
				a.crateSpawned()
			} else if spot := a.remoteSpot(e.PowerUpID); spot != nil {
				spot.waiting = true
			}
		case EventHit:
			if _, ours := a.battle.tallies[e.ShooterID]; ours {
				a.battle.totals.Hits++
				a.removeBullet(e.BulletID)
			}
		case EventKill:
			a.scored(e.ShooterID, e.BulletID)
		case EventSpecial:
		}
	}
}

// grant hands one of our power-ups to the first Crustacean that claims it.
func (a *Arena) grant(id uint8, troop uint32) {
	for i := range a.powerUps {
		spot := &a.powerUps[i]
		if spot.id != id || !spot.waiting {
			continue
		}
		spot.take(a.now)
		a.emit(Event{Type: EventPickup, PowerUpID: id, TroopID: troop})
	}
}

// pickedUp applies the owner's answer to a claim: the effect when it was ours, nothing otherwise.
func (a *Arena) pickedUp(id uint8, troop uint32) {
	spot := a.remoteSpot(id)
	if spot == nil {
		return
	}
	spot.waiting = false
	delete(a.peer.claims, id)
	if id == airdropCrustaceanz {
		a.peer.pendingCrate = false
	}
	if p, ok := a.troops[troop]; ok && p.alive {
		a.apply(p, spot.kind)
		if spot.kind == powerUpRally {
			a.rally(p)
		}
	}
}

// claim asks the owner for one of its power-ups, once until it answers.
func (a *Arena) claim(p *Fighter) {
	for i := range a.peer.powerUps {
		spot := &a.peer.powerUps[i]
		if !spot.waiting || math.Hypot(p.x-spot.x, p.y-spot.y) > classOf(p.Class).Radius+powerUpRadius {
			continue
		}
		if _, pending := a.peer.claims[spot.id]; pending {
			continue
		}
		a.peer.claims[spot.id] = a.now + claimTimeout
		a.emit(Event{Type: EventClaim, PowerUpID: spot.id, TroopID: p.ID})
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

// removeBullet drops one of our bullets that hit, if it is still flying here.
func (a *Arena) removeBullet(id uint32) {
	for i, b := range a.bullets {
		if b.id == id && b.faction == factionOf(0) {
			a.bullets = append(a.bullets[:i], a.bullets[i+1:]...)

			return
		}
	}
}
