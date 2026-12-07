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

func crab(id uint32, x, y float64) Troop {
	return Troop{ID: CrustaceanBit | id, X: x, Y: y, HP: maxHP}
}

func frameIDs(a *Arena) map[uint32]bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	ids := map[uint32]bool{}
	for _, record := range a.view(View{X: 0, Y: 0, W: maxViewW, H: maxViewH}).Troops {
		ids[record.ID] = true
	}

	return ids
}

func TestMirrorsFollowThePeersTicksAndLeaveWithTheLink(t *testing.T) {
	a := newArena(t, 0)
	place(t, a, 1500, 1600)
	s := link(t, a)

	receive(a, LinkTick{Troops: []Troop{crab(1, 100, 100), crab(2, 200, 200), {ID: 99, HP: maxHP}}})
	if ids := frameIDs(a); !ids[CrustaceanBit|1] || !ids[CrustaceanBit|2] || ids[99] {
		t.Fatalf("frame lists %v, want both Crustaceanz and no Gopher posing as one", ids)
	}

	receive(a, LinkTick{Troops: []Troop{crab(2, 200, 200)}})
	if ids := frameIDs(a); ids[CrustaceanBit|1] || !ids[CrustaceanBit|2] {
		t.Fatalf("frame lists %v, want the missing Crustacean gone", ids)
	}

	a.mu.Lock()
	a.drop(s)
	a.mu.Unlock()
	if ids := frameIDs(a); len(ids) != 1 {
		t.Fatalf("frame lists %v after the link dropped, want only the Gopher", ids)
	}
}

func TestPeerBulletsHurtGopherzAndReportHitsAndKills(t *testing.T) {
	a := newArena(t, 0)
	p := place(t, a, lane[0], lane[1])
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
	if kills := sent(a, EventKill); len(kills) != 1 || kills[0].BulletID != CrustaceanBit|14 || kills[0].VictimID != p.ID {
		t.Fatalf("kills %+v, want one by the fifth bullet", kills)
	}
	if p.alive || a.battle.totals.Deaths != 1 || a.battle.lead.Biggest.Faction != FactionCrustaceanz {
		t.Fatalf("alive %v, %d deaths, lead %+v, want dead and Crustaceanz ahead", p.alive, a.battle.totals.Deaths, a.battle.lead.Biggest)
	}
}

func TestGopherBulletsPassThroughMirrorsAndGoToThePeer(t *testing.T) {
	a := newArena(t, 0)
	shooter := place(t, a, lane[0], lane[1])
	link(t, a)
	receive(a, LinkTick{Troops: []Troop{crab(1, lane[0]+150, lane[1])}})

	shooter.SetInput(Input{Fire: true})
	run(a, 0.3)

	bullets := sent(a, EventBullet)
	if len(bullets) == 0 || bullets[0].ShooterID != shooter.ID || bullets[0].BulletID&CrustaceanBit != 0 {
		t.Fatalf("bullet events %+v, want the Gopher's shots with Gopher IDs", bullets)
	}
	if hits := sent(a, EventHit); len(hits) != 0 || a.battle.totals.Hits != 0 {
		t.Fatalf("hits %+v, want the peer to decide hits on its own troops", hits)
	}
}

func TestTheFirstClaimOnAGopherPowerUpWins(t *testing.T) {
	a := newArena(t, 0)
	link(t, a)
	id := a.powerUps[0].id

	receive(a, LinkTick{Events: []Event{
		{Type: EventClaim, PowerUpID: id, TroopID: CrustaceanBit | 1},
		{Type: EventClaim, PowerUpID: id, TroopID: CrustaceanBit | 2},
	}})

	pickups := sent(a, EventPickup)
	if len(pickups) != 1 || pickups[0].PowerUpID != id || pickups[0].TroopID != CrustaceanBit|1 {
		t.Fatalf("pickups %+v, want one for the first claimant", pickups)
	}
	if a.powerUps[0].waiting {
		t.Fatal("the power-up still waits after it was granted")
	}
}

func TestClaimingACrustaceanPowerUpWaitsForItsOwner(t *testing.T) {
	a := newArena(t, 0)
	spot := a.peer.powerUps[0]
	p := place(t, a, spot.x, spot.y)
	link(t, a)

	run(a, 0.5)
	if claims := sent(a, EventClaim); len(claims) != 0 {
		t.Fatalf("claims %+v before the owner spawned it, want none", claims)
	}

	receive(a, LinkTick{Events: []Event{{Type: EventSpawn, PowerUpID: spot.id}}})
	run(a, 0.5)
	if claims := sent(a, EventClaim); len(claims) != 1 || claims[0].PowerUpID != spot.id || claims[0].TroopID != p.ID {
		t.Fatalf("claims %+v, want one until the owner answers", claims)
	}
	run(a, claimTimeout)
	if claims := sent(a, EventClaim); len(claims) != 2 {
		t.Fatalf("%d claims, want a second once the first went unanswered", len(claims))
	}

	receive(a, LinkTick{Events: []Event{{Type: EventPickup, PowerUpID: spot.id, TroopID: p.ID}}})
	effect := p.speedUntil
	if spot.kind == powerUpRapid {
		effect = p.rapidUntil
	}
	if !active(a.now, effect) || a.battle.totals.PowerUps != 1 {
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
	// No crate lands before the first step, so only the 11 spots still waiting are announced.
	if len(spawns) != len(a.powerUps)-2 {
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
	receive(a, LinkTick{Troops: []Troop{crab(1, 100, 100)}})

	link(t, a)

	select {
	case <-old.done:
	default:
		t.Fatal("the old session is still open")
	}
	if len(a.peer.troops) != 0 {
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

func TestThePeersStatsJoinTheBattleAndStaleOnesAreIgnored(t *testing.T) {
	a := newArena(t, 0)
	place(t, a, lane[0], lane[1])
	link(t, a)
	a.mu.Lock()
	a.battle.ace = &Ace{ID: 1, Tag: "Brave Gopher", Faction: FactionGopherz, Kills: 3, At: 50}
	a.battle.veteran = &Veteran{ID: 1, Seconds: 100}
	a.mu.Unlock()
	stats := LinkStats{
		Type: "stats", Battle: a.battle.id, Process: "p1",
		Totals:  Totals{Kills: 4, Alive: 25},
		Ace:     &Ace{ID: enemy, Tag: "Calm Crab", Faction: FactionCrustaceanz, Kills: 3, At: 40},
		Veteran: &Veteran{ID: enemy, Seconds: 90},
		Viewers: 2, Meter: Meter{Runtime: "rust"}, Runtime: Runtime{Runtime: "rust", PeakTroops: 25},
	}

	a.mu.Lock()
	a.textMessage(mustJSON(stats))()
	stale := stats
	stale.Battle, stale.Totals.Kills = a.battle.id-3600, 99
	a.textMessage(mustJSON(stale))()
	b := a.merged()
	a.mu.Unlock()

	if b.Factions[FactionCrustaceanz].Kills != 4 || b.Runtime[FactionCrustaceanz].PeakTroops != 25 || b.Meters[FactionCrustaceanz].Runtime != "rust" {
		t.Fatalf("battle %+v, want Crustaceanz's totals, runtime and meter from its stats", b)
	}
	if b.Ace.ID != enemy || b.Veteran.ID != 1 || b.Viewers != 2 {
		t.Fatalf("ace %+v veteran %+v viewers %d, want the Crustacean who got 3 kills first, the Gopher veteran, and 2 viewers", b.Ace, b.Veteran, b.Viewers)
	}
}
