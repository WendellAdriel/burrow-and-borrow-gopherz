package arena

import (
	"math"
	"testing"
)

// These tests stand in for the Crustaceanz server: they open a session by hand, feed the arena
// link ticks, and read the events it queues for the peer.

func link(t *testing.T, a *Arena) *session {
	t.Helper()
	s := newSession()
	a.mu.Lock()
	a.open(s)
	a.mu.Unlock()

	return s
}

func receive(a *Arena, t LinkTick) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.receive(t)
}

// sent takes the events queued for the peer so far.
func sent(a *Arena, kind EventType) []Event {
	a.mu.Lock()
	defer a.mu.Unlock()
	var events []Event
	for _, e := range a.peer.outbox {
		if e.Type == kind {
			events = append(events, e)
		}
	}

	return events
}

func crab(id uint32, x, y float64, flags uint8) Player {
	return Player{ID: CrustaceanBit | id, X: x, Y: y, HP: maxHP, Flags: flags, Name: "Ferris"}
}

func frameIDs(a *Arena, p *Fighter) map[uint32]bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	ids := map[uint32]bool{}
	for _, record := range a.view(p).Players {
		ids[record.ID] = true
	}

	return ids
}

func TestMirrorsFollowThePeersTicksAndLeaveWithTheLink(t *testing.T) {
	a := newArena(t, 0)
	p := join(t, a, 1500, 1600)
	s := link(t, a)

	receive(a, LinkTick{Players: []Player{crab(1, 100, 100, 0), crab(2, 200, 200, 0), {ID: 99, HP: maxHP}}})
	if ids := frameIDs(a, p); !ids[CrustaceanBit|1] || !ids[CrustaceanBit|2] || ids[99] {
		t.Fatalf("frame lists %v, want both Crustaceanz and no Gopher posing as one", ids)
	}

	receive(a, LinkTick{Players: []Player{crab(2, 200, 200, 0)}})
	if ids := frameIDs(a, p); ids[CrustaceanBit|1] || !ids[CrustaceanBit|2] {
		t.Fatalf("frame lists %v, want the missing Crustacean gone", ids)
	}

	a.mu.Lock()
	a.drop(s)
	a.mu.Unlock()
	if ids := frameIDs(a, p); len(ids) != 1 {
		t.Fatalf("frame lists %v after the link dropped, want only the player", ids)
	}
}

func TestPeerBulletsHurtGopherzAndReportHitsAndKills(t *testing.T) {
	a := newArena(t, 0)
	p := join(t, a, 1500, 1600)
	run(a, spawnProtection)
	link(t, a)
	shooter := uint32(CrustaceanBit | 3)

	for i := range uint32(5) {
		receive(a, LinkTick{Events: []Event{{Type: EventBullet, BulletID: CrustaceanBit | (10 + i), ShooterID: shooter, X: p.x + 100, Y: p.y, Angle: math.Pi}}})
		run(a, 0.15)
	}

	hits := sent(a, EventHit)
	if len(hits) != 5 || hits[0].BulletID != CrustaceanBit|10 || hits[0].ShooterID != shooter || hits[0].VictimID != p.ID {
		t.Fatalf("hits %+v, want five naming bullet, shooter, and victim", hits)
	}
	if kills := sent(a, EventKill); len(kills) != 1 || kills[0].ShooterID != shooter || kills[0].VictimID != p.ID {
		t.Fatalf("kills %+v, want one by the Crustacean", kills)
	}
	if p.alive || p.killerFaction != factionName(1) {
		t.Fatalf("alive %v killed by %q, want dead at a Crustacean's claws", p.alive, p.killerFaction)
	}
}

func TestGopherBulletsPassThroughMirrorsAndGoToThePeer(t *testing.T) {
	a := newArena(t, 0)
	shooter := join(t, a, 1500, 1600)
	link(t, a)
	receive(a, LinkTick{Players: []Player{crab(1, 1650, 1600, 0)}})

	shooter.SetInput(Input{Fire: true})
	run(a, 0.3)

	bullets := sent(a, EventBullet)
	if len(bullets) == 0 || bullets[0].ShooterID != shooter.ID || bullets[0].BulletID&CrustaceanBit != 0 {
		t.Fatalf("bullet events %+v, want the Gopher's shots with Gopher IDs", bullets)
	}
	if hits := sent(a, EventHit); len(hits) != 0 || shooter.score != 0 {
		t.Fatalf("hits %+v and score %d, want the peer to decide hits on its own players", hits, shooter.score)
	}
}

func TestHitsAndKillsFromThePeerScoreForTheGopher(t *testing.T) {
	a := newArena(t, 0)
	shooter := join(t, a, 1500, 1600)
	link(t, a)
	a.mu.Lock()
	a.spawnBullet(shooter.ID, 0, 0, 0)
	bulletID := a.bullets[0].id
	a.mu.Unlock()

	receive(a, LinkTick{Events: []Event{
		{Type: EventHit, BulletID: bulletID, ShooterID: shooter.ID, VictimID: CrustaceanBit | 1},
		{Type: EventKill, ShooterID: shooter.ID, VictimID: CrustaceanBit | 1},
	}})

	if shooter.score != hitPoints+killPoints {
		t.Fatalf("score %d, want %d", shooter.score, hitPoints+killPoints)
	}
	if len(a.bullets) != 0 {
		t.Fatalf("%d bullets, want the bullet that hit removed", len(a.bullets))
	}
}

func TestTheFirstClaimOnAGopherPowerUpWins(t *testing.T) {
	a := newArena(t, 0)
	link(t, a)
	id := a.powerUps[0].id

	receive(a, LinkTick{Events: []Event{
		{Type: EventClaim, PowerUpID: id, PlayerID: CrustaceanBit | 1},
		{Type: EventClaim, PowerUpID: id, PlayerID: CrustaceanBit | 2},
	}})

	pickups := sent(a, EventPickup)
	if len(pickups) != 1 || pickups[0].PowerUpID != id || pickups[0].PlayerID != CrustaceanBit|1 {
		t.Fatalf("pickups %+v, want one for the first claimant", pickups)
	}
	if a.powerUps[0].waiting {
		t.Fatal("the power-up still waits after it was granted")
	}
}

func TestClaimingACrustaceanPowerUpWaitsForItsOwner(t *testing.T) {
	a := newArena(t, 0)
	spot := a.peer.powerUps[0]
	p := join(t, a, spot.x, spot.y)
	link(t, a)

	run(a, 0.5)
	if claims := sent(a, EventClaim); len(claims) != 0 {
		t.Fatalf("claims %+v before the owner spawned it, want none", claims)
	}

	receive(a, LinkTick{Events: []Event{{Type: EventSpawn, PowerUpID: spot.id}}})
	run(a, 0.5)
	if claims := sent(a, EventClaim); len(claims) != 1 || claims[0].PowerUpID != spot.id || claims[0].PlayerID != p.ID {
		t.Fatalf("claims %+v, want one until the owner answers", claims)
	}
	run(a, claimTimeout)
	if claims := sent(a, EventClaim); len(claims) != 2 {
		t.Fatalf("%d claims, want a second once the first went unanswered", len(claims))
	}

	receive(a, LinkTick{Events: []Event{{Type: EventPickup, PowerUpID: spot.id, PlayerID: p.ID}}})
	effect := p.speedUntil
	if spot.kind == powerUpRapid {
		effect = p.rapidUntil
	}
	if !active(a.now, effect) {
		t.Fatalf("the %d power-up had no effect after the owner granted it", spot.kind)
	}
	if a.peer.powerUps[0].waiting {
		t.Fatal("the power-up still shows after the owner handed it out")
	}
}

func TestOpeningTheLinkAnnouncesWaitingPowerUps(t *testing.T) {
	a := newArena(t, 0)
	a.powerUps[0].waiting = false

	link(t, a)

	spawns := sent(a, EventSpawn)
	if len(spawns) != len(a.powerUps)-1 {
		t.Fatalf("%d spawns, want one per waiting Gopher power-up", len(spawns))
	}
	for _, e := range spawns {
		if e.PowerUpID%2 != 0 || e.PowerUpID == a.powerUps[0].id {
			t.Fatalf("spawn for power-up %d, want only waiting even ones", e.PowerUpID)
		}
	}
}

func TestANewSessionReplacesTheOldOne(t *testing.T) {
	a := newArena(t, 0)
	old := link(t, a)
	receive(a, LinkTick{Players: []Player{crab(1, 100, 100, 0)}})

	link(t, a)

	select {
	case <-old.done:
	default:
		t.Fatal("the old session is still open")
	}
	if len(a.peer.players) != 0 {
		t.Fatal("the new session kept the old session's mirrors")
	}
}

func TestAPeerThatFallsBehindLosesTheLink(t *testing.T) {
	s := newSession()
	for range linkBacklog {
		s.send(0, nil)
	}
	select {
	case <-s.done:
		t.Fatal("closed with a full backlog but nothing over it")
	default:
	}

	s.send(0, nil)

	select {
	case <-s.done:
	default:
		t.Fatal("still open with the peer behind the backlog")
	}
}

func TestBotsEvenOutTheSidesAcrossTheLink(t *testing.T) {
	a := newArena(t, 2)
	join(t, a, 1500, 1600)
	link(t, a)
	receive(a, LinkTick{Players: []Player{
		crab(1, 0, 0, FlagHuman), crab(2, 0, 0, FlagHuman), crab(3, 0, 0, FlagHuman), crab(4, 0, 0, 0),
	}})

	run(a, 1.0/TickRate)

	a.mu.Lock()
	defer a.mu.Unlock()
	if bots, humans := a.count(true), a.count(false); bots+humans != 3 || bots != 2 {
		t.Fatalf("%d bots and %d humans, want the side at three to match three Crustacean humans", bots, humans)
	}
}
