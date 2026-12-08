package arena

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"testing"
	"time"
)

// Tests run at 14:00 to 15:00 UTC on 2026-12-07 unless they say otherwise, the forest's hour.
// Expected numbers come from the war rules: radius 20, speed 260/s, bullets 900/s for 900 units,
// 20 damage, a shot every 250 ms (125 ms with Rapid Fire), a 15 s special cooldown, and no
// respawns. Spots come from protocol/maps/forest.json: the lane along y 200 from x 500 to 1600 is clear,
// and the log at x 1802, y 3857 has open ground to its left.

const enemy = CrustaceanBit | 7

// A grunt's radius and HP.
const (
	troopRadius = 20.0
	maxHP       = 100
)

var (
	lane = [2]float64{500, 200}
	// wallStart is 160 units left of the log at x 1802; a troop against it stops at x 1782.
	wallStart = [2]float64{1642, 3887}
	// open has no obstacle or edge within 190 units, room for a Goroutine Burst.
	open = [2]float64{250, 300}
)

// clock is a wall clock tests move by hand.
type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

func newArena(t *testing.T, base int) *Arena {
	t.Helper()
	a, _ := newArenaAt(t, base, time.Date(2026, 12, 7, 14, 30, 0, 0, time.UTC))

	return a
}

func newArenaAt(t *testing.T, base int, at time.Time) (*Arena, *clock) {
	t.Helper()
	c := &clock{now: at}
	a := New(Config{BaseTroops: base, MaxTroops: 5, MaxPerAddress: 5, MaxViewers: 10, Now: c.Now})
	t.Cleanup(a.Close)

	return a, c
}

// place adds a Gopher with no goroutine, so only the test sets its input.
func place(t *testing.T, a *Arena, x, y float64) *Fighter {
	t.Helper()

	return placeAs(t, a, ClassGrunt, x, y)
}

// run steps the world at the real tick rate for the given number of seconds.
func run(a *Arena, seconds float64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for range int(math.Round(seconds * TickRate)) {
		a.advance(1.0 / TickRate)
	}
}

// shoot fires a Crustacean bullet at the troop from 100 units to its right.
func shoot(a *Arena, p *Fighter) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.nextBullet++
	a.bullets = append(a.bullets, bullet{id: CrustaceanBit | a.nextBullet, shooter: enemy, faction: 1, x: p.x + 100, y: p.y, angle: math.Pi})
}

func near(got, want float64) bool { return math.Abs(got-want) < 1e-6 }

func TestTroopsWalkAtTheirSpeedAndStopAtWallsAndEdges(t *testing.T) {
	a := newArena(t, 0)
	walker := place(t, a, lane[0], lane[1])
	edge := place(t, a, 100, 200)
	wall := place(t, a, wallStart[0], wallStart[1])
	walker.SetInput(Input{MovePower: 255})
	edge.SetInput(Input{MoveAngle: math.Pi, MovePower: 255})
	wall.SetInput(Input{MovePower: 255})

	run(a, 1)

	if !near(walker.x, 760) || !near(walker.y, 200) {
		t.Fatalf("walker at (%v, %v), want (760, 200)", walker.x, walker.y)
	}
	if !near(edge.x, 20) {
		t.Fatalf("edge walker at x %v, want 20", edge.x)
	}
	if !near(wall.x, 1782) {
		t.Fatalf("wall walker at x %v, want 1782 against the log at 1802", wall.x)
	}
}

func TestSpeedMakesTroopsFortyPercentFaster(t *testing.T) {
	a := newArena(t, 0)
	p := place(t, a, lane[0], lane[1])
	p.speedUntil = 100
	p.SetInput(Input{MovePower: 255})

	run(a, 1)

	if !near(p.x, 500+364) {
		t.Fatalf("x %v, want 864", p.x)
	}
}

func TestALongStepCannotCarryATroopThroughAWall(t *testing.T) {
	a := newArena(t, 0)
	p := place(t, a, 1780, wallStart[1])
	p.speedUntil = 100
	p.SetInput(Input{MovePower: 255})

	a.mu.Lock()
	a.advance(0.25)
	a.mu.Unlock()

	if p.x > 1782 {
		t.Fatalf("x %v, want the troop held at 1782 by the log at 1802", p.x)
	}
}

func TestBulletsStopAtObstaclesAndExpireAtTheirRange(t *testing.T) {
	a := newArena(t, 0)
	walled := place(t, a, 1722, wallStart[1])
	inLane := place(t, a, lane[0], lane[1])
	walled.SetInput(Input{Fire: true})
	inLane.SetInput(Input{Fire: true})
	run(a, 0.05)
	walled.SetInput(Input{})
	inLane.SetInput(Input{})

	if len(a.bullets) != 2 {
		t.Fatalf("%d bullets after firing, want 2", len(a.bullets))
	}

	run(a, 0.05)
	if len(a.bullets) != 1 || a.bullets[0].shooter != inLane.ID {
		t.Fatalf("bullets %+v, want only the open lane's after the log", a.bullets)
	}

	run(a, 0.85)
	if len(a.bullets) != 1 {
		t.Fatal("the bullet expired before flying 900 units")
	}
	run(a, 0.05)
	if len(a.bullets) != 0 {
		t.Fatalf("bullet still flying at %v after 900 units", a.bullets[0].traveled)
	}
}

func TestAFactionNeverHitsItself(t *testing.T) {
	a := newArena(t, 0)
	shooter := place(t, a, lane[0], lane[1])
	teammate := place(t, a, lane[0]+200, lane[1])
	shooter.SetInput(Input{Fire: true})

	run(a, 0.5)

	if teammate.hp != maxHP {
		t.Fatalf("teammate hp %d, want %d", teammate.hp, maxHP)
	}
}

func TestFireRateIsEnforcedAndShotsCounted(t *testing.T) {
	for _, c := range []struct {
		name  string
		rapid bool
		shots int
	}{{"normal", false, 4}, {"rapid fire", true, 8}} {
		t.Run(c.name, func(t *testing.T) {
			a := newArena(t, 0)
			p := place(t, a, lane[0], lane[1])
			if c.rapid {
				p.rapidUntil = 100
			}
			p.SetInput(Input{Fire: true})

			run(a, 1)

			if a.battle.totals.Shots != c.shots {
				t.Fatalf("%d shots in a second, want %d", a.battle.totals.Shots, c.shots)
			}
		})
	}
}

func TestGoroutineBurstFiresTwelveBulletsEveryFifteenSeconds(t *testing.T) {
	a := newArena(t, 0)
	p := place(t, a, open[0], open[1])
	p.SetInput(Input{Special: true})

	run(a, 0.05)
	if a.battle.totals.Shots != burstBullets || a.battle.totals.Specials != 1 {
		t.Fatalf("%d shots and %d specials, want %d and 1", a.battle.totals.Shots, a.battle.totals.Specials, burstBullets)
	}

	run(a, 14.95)
	if a.battle.totals.Specials != 1 {
		t.Fatalf("%d specials before the cooldown ended, want 1", a.battle.totals.Specials)
	}

	run(a, 0.05)
	if a.battle.totals.Shots != 2*burstBullets || a.battle.totals.Specials != 2 {
		t.Fatalf("%d shots after the cooldown, want %d", a.battle.totals.Shots, 2*burstBullets)
	}
}

func TestGoroutineBurstFansItsBulletsEvenlyAcrossSixtyDegreesOfTheAim(t *testing.T) {
	a := newArena(t, 0)
	p := place(t, a, open[0], open[1])
	aim := 2.5
	p.SetInput(Input{Special: true, AimAngle: aim})

	run(a, 0.05)
	offsets := make([]float64, 0, len(a.bullets))
	for _, b := range a.bullets {
		offsets = append(offsets, math.Remainder(b.angle-aim, 2*math.Pi))
	}
	slices.Sort(offsets)
	if len(offsets) != 12 {
		t.Fatalf("%d bullets, want 12", len(offsets))
	}
	for i, off := range offsets {
		if want := -math.Pi/6 + float64(i)*math.Pi/33; math.Abs(off-want) > 1e-9 {
			t.Fatalf("bullet %d is %.4f rad off the aim, want %.4f", i, off, want)
		}
	}
}

func TestPowerUpsLastEightSecondsAndComeBackAfterTwenty(t *testing.T) {
	a := newArena(t, 0)
	spot := a.powerUps[0]
	p := place(t, a, spot.x, spot.y)

	run(a, 0.05)
	if !active(a.now, p.speedUntil) || a.powerUps[0].waiting || a.battle.totals.PowerUps != 1 {
		t.Fatal("standing on the speed power-up didn't pick it up")
	}
	a.mu.Lock()
	p.x, p.y = lane[0], lane[1]
	a.mu.Unlock()

	run(a, 7.9)
	if !active(a.now, p.speedUntil) {
		t.Fatal("speed wore off before 8 s")
	}
	run(a, 0.1)
	if active(a.now, p.speedUntil) {
		t.Fatal("speed lasted past 8 s")
	}

	run(a, 11.9)
	if a.powerUps[0].waiting {
		t.Fatal("the power-up came back before 20 s")
	}
	run(a, 0.1)
	if !a.powerUps[0].waiting {
		t.Fatal("the power-up didn't come back after 20 s")
	}
}

func TestOnlyEvenPowerUpsOnTheGopherHalfBelongToGopherz(t *testing.T) {
	a := newArena(t, 0)

	for _, spot := range a.powerUps[:len(a.powerUps)-1] {
		if spot.id%2 != 0 || spot.x >= a.world.Width/2 {
			t.Fatalf("Gopherz owns power-up %d at x %v", spot.id, spot.x)
		}
	}
	if len(a.powerUps) != 13 || a.powerUps[12].id != airdropGopherz {
		t.Fatalf("%d power-ups, want 12 spots and the Gopherz airdrop crate", len(a.powerUps))
	}
}

func TestTheDeadNeverComeBack(t *testing.T) {
	a := newArena(t, 0)
	p := place(t, a, lane[0], lane[1])
	link(t, a)

	run(a, 2)
	for range 5 {
		shoot(a, p)
		run(a, 0.15)
	}

	if p.alive {
		t.Fatal("alive after five hits")
	}
	kills := sent(a, EventKill)
	if len(kills) != 1 || kills[0].BulletID == 0 || kills[0].ShooterID != enemy || kills[0].VictimID != p.ID {
		t.Fatalf("kills %+v, want one naming the bullet, the Crustacean, and the troop", kills)
	}
	if got := a.battle.totals; got.Deaths != 1 || !near(got.AverageLifespanSeconds, 2.7) {
		t.Fatalf("%d deaths living %v s, want 1 living 2.7 s", got.Deaths, got.AverageLifespanSeconds)
	}

	run(a, 10)
	if _, ok := a.troops[p.ID]; ok || a.alive() != 0 {
		t.Fatalf("%d alive and the dead troop kept: %v, want it gone for good", a.alive(), ok)
	}
}

func TestProtectedTroopsLetBulletsPass(t *testing.T) {
	a := newArena(t, 0)
	p := place(t, a, lane[0], lane[1])
	p.protectedUntil = spawnProtection

	shoot(a, p)
	run(a, 0.15)

	if p.hp != maxHP {
		t.Fatalf("hp %d while protected, want %d", p.hp, maxHP)
	}
}

func TestBaseTroopsTopTheSideUpToTwentyWithoutRespawning(t *testing.T) {
	a := newArena(t, 20)
	run(a, 0.05)
	if got := a.alive(); got != 20 || a.battle.totals.Fielded != 20 {
		t.Fatalf("%d alive of %d fielded, want 20 of 20", got, a.battle.totals.Fielded)
	}

	a.mu.Lock()
	for _, p := range a.troops {
		p.alive = false
		a.died(p)

		break
	}
	a.mu.Unlock()
	run(a, 0.05)

	if got := a.alive(); got != 20 || len(a.troops) != 20 || a.battle.totals.Fielded != 21 {
		t.Fatalf("%d alive, %d kept, %d fielded, want a new troop in place of the dead one", got, len(a.troops), a.battle.totals.Fielded)
	}
}

func TestReinforcementsStopAtTheCapAndWaitASecondPerAddress(t *testing.T) {
	a, c := newArenaAt(t, 3, time.Date(2026, 12, 7, 14, 30, 0, 0, time.UTC))
	run(a, 0.05)

	for _, address := range []string{"10.0.0.1", "10.0.0.2"} {
		troop, err := a.Reinforce(address, ClassGrunt)
		if err != nil {
			t.Fatal(err)
		}
		zone := a.world.Spawns[string(FactionGopherz)]
		if troop.Flags&FlagReinforcement == 0 || troop.Flags&FlagProtected == 0 || troop.X < zone.X || troop.X > zone.X+zone.W {
			t.Fatalf("troop %+v, want a protected reinforcement in the spawn zone", troop)
		}
	}

	c.now = c.now.Add(400 * time.Millisecond)
	var wait *WaitError
	if _, err := a.Reinforce("10.0.0.1", ClassGrunt); !errors.As(err, &wait) || wait.RetryAfter != 600*time.Millisecond {
		t.Fatalf("a second troop 400 ms later: %v, want a wait of 600 ms", err)
	}
	c.now = c.now.Add(600 * time.Millisecond)
	if _, err := a.Reinforce("10.0.0.1", ClassGrunt); !errors.Is(err, ErrFull) {
		t.Fatalf("a sixth troop a second later: %v, want ErrFull at the cap of 5", err)
	}
	if got := a.battle.totals; got.Fielded != 5 || got.Reinforcements != 2 || got.PeakAlive != 5 {
		t.Fatalf("%d fielded with %d reinforcements, peak %d, want 5 with 2, peak 5", got.Fielded, got.Reinforcements, got.PeakAlive)
	}

	a.mu.Lock()
	for _, p := range a.troops {
		p.alive = false

		break
	}
	a.mu.Unlock()
	if _, err := a.Reinforce("10.0.0.1", ClassGrunt); err != nil {
		t.Fatalf("an add right after a refused one: %v, want it to go through", err)
	}
}

func TestEveryHourANewBattleStartsFromTwentyTroops(t *testing.T) {
	a, c := newArenaAt(t, 20, time.Date(2026, 12, 7, 14, 59, 59, 0, time.UTC))
	a.Step()
	old := place(t, a, lane[0], lane[1])
	s := link(t, a)
	a.mu.Lock()
	a.battle.totals.Kills = 5
	a.mu.Unlock()

	c.now = c.now.Add(time.Second)
	a.Step()

	final := false
	for len(s.out) > 0 {
		message := <-s.out
		var stats LinkStats
		if json.Unmarshal(message.data, &stats) == nil && stats.Final {
			final = stats.Totals.Kills == 5 && stats.Veteran != nil
		}
	}
	if !final {
		t.Fatal("no final stats with the old battle's kills and Veteran went to the peer")
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if want := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC).Unix(); a.battle.id != want {
		t.Fatalf("battle %d, want %d", a.battle.id, want)
	}
	if _, ok := a.troops[old.ID]; ok || a.alive() != 20 || a.battle.totals.Kills != 0 || a.battle.totals.Fielded != 20 {
		t.Fatalf("old troop kept %v, %d alive, totals %+v, want 20 fresh troops and zeroed totals", ok, a.alive(), a.battle.totals)
	}
}

func TestTheAceCountsFromTheHourAndKeepsKillsLandedAfterItDied(t *testing.T) {
	a, c := newArenaAt(t, 0, time.Date(2026, 12, 7, 14, 30, 0, 0, time.UTC))
	first := place(t, a, lane[0], lane[1])
	second := place(t, a, lane[0]+100, lane[1])

	a.mu.Lock()
	a.scored(first.ID, 0)
	c.now = c.now.Add(10 * time.Second)
	a.scored(second.ID, 0)
	if a.battle.ace.ID != first.ID || a.battle.ace.At != 1800 {
		t.Fatalf("ace %+v on a tie, want the first to one kill, 1800 s into the battle", a.battle.ace)
	}
	second.alive = false
	a.mu.Unlock()
	run(a, 0.05)

	a.mu.Lock()
	defer a.mu.Unlock()
	c.now = c.now.Add(10 * time.Second)
	a.scored(second.ID, 0)
	if ace := a.battle.ace; ace.ID != second.ID || ace.Kills != 2 || ace.At != 1820 || ace.Tag != second.Tag() {
		t.Fatalf("ace %+v, want the buried second troop with 2 kills at 1820 s", ace)
	}
}

func TestTheVeteranIsTheLongestLifeAliveOrDead(t *testing.T) {
	a := newArena(t, 0)
	early := place(t, a, lane[0], lane[1])
	run(a, 10)
	late := place(t, a, lane[0]+100, lane[1])

	a.mu.Lock()
	early.alive = false
	a.died(early)
	a.mu.Unlock()
	run(a, 5)
	a.mu.Lock()
	a.checkVeteran(late)
	if a.battle.veteran.ID != early.ID || !near(a.battle.veteran.Seconds, 10) {
		t.Fatalf("veteran %+v, want the dead troop that lived 10 s", a.battle.veteran)
	}
	a.mu.Unlock()

	run(a, 6)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.checkVeteran(late)
	if a.battle.veteran.ID != late.ID || !near(a.battle.veteran.Seconds, 11) {
		t.Fatalf("veteran %+v, want the living troop at 11 s", a.battle.veteran)
	}
}

func TestLeadChangesOnlyWhenTheOtherSideGetsAhead(t *testing.T) {
	var b battle
	for _, kills := range [][2]int{{1, 0}, {1, 1}, {2, 1}, {2, 3}, {2, 5}, {6, 5}} {
		b.countLead(kills[0], kills[1])
	}

	if b.lead.Changes != 2 {
		t.Fatalf("%d lead changes, want 2: Crustaceanz took it, then Gopherz took it back", b.lead.Changes)
	}
	if want := (Lead{Faction: FactionCrustaceanz, Kills: 3}); b.lead.Biggest == nil || *b.lead.Biggest != want {
		t.Fatalf("biggest lead %+v, want %+v", b.lead.Biggest, want)
	}
}

func TestHitsKillsAndBurstKillsReportedByThePeerAreCounted(t *testing.T) {
	a := newArena(t, 0)
	p := place(t, a, open[0], open[1])
	p.SetInput(Input{Special: true})
	run(a, 0.05)
	p.SetInput(Input{Fire: true})
	run(a, 0.05)
	p.SetInput(Input{})
	burst, shot := a.bullets[0].id, a.bullets[len(a.bullets)-1].id
	// The peer reports after our copies of the bullets are gone.
	run(a, 1)

	receive(a, LinkTick{Events: []Event{
		{Type: EventHit, BulletID: burst, ShooterID: p.ID, VictimID: enemy},
		{Type: EventKill, BulletID: burst, ShooterID: p.ID, VictimID: enemy},
		{Type: EventHit, BulletID: shot, ShooterID: p.ID, VictimID: enemy + 1},
		{Type: EventKill, BulletID: shot, ShooterID: p.ID, VictimID: enemy + 1},
		{Type: EventHit, BulletID: 999, ShooterID: 999, VictimID: enemy + 2},
		{Type: EventKill, BulletID: 999, ShooterID: 999, VictimID: enemy + 2},
	}})

	got := a.battle.totals
	if got.Shots != burstBullets+1 || got.Hits != 2 || got.Kills != 2 || got.SpecialEffect != 1 || got.Specials != 1 {
		t.Fatalf("totals %+v, want 13 shots, 2 hits, 2 kills, 1 Burst kill, 1 special, and nothing for the last hour's shooter", got)
	}
}

func TestATroopWithNoEnemyInSightMarchesTowardTheNearest(t *testing.T) {
	a := newArena(t, 0)
	p := place(t, a, lane[0], lane[1])
	a.peer.troops[enemy] = Troop{ID: enemy, X: lane[0], Y: 1500, HP: maxHP}
	a.peer.troops[enemy+1] = Troop{ID: enemy + 1, X: 4000, Y: 200, HP: maxHP}

	input, steer := a.decide(p)

	if !steer || input.Fire || !near(input.MoveAngle, math.Pi/2) {
		t.Fatalf("input %+v steer %v, want a march straight down to the nearest enemy without firing", input, steer)
	}
}

func TestAGopherBurstsIntoACrowd(t *testing.T) {
	a := newArena(t, 0)
	p := place(t, a, lane[0], lane[1])
	for i := range uint32(3) {
		a.peer.troops[enemy+i] = Troop{ID: enemy + i, X: lane[0] + 300 + float64(i)*50, Y: lane[1], HP: maxHP}
	}

	input, _ := a.decide(p)
	if !input.Fire || !input.Special {
		t.Fatalf("input %+v, want firing and the special with three enemies within 500", input)
	}

	delete(a.peer.troops, enemy+2)
	if input, _ = a.decide(p); input.Special {
		t.Fatal("used the special on two enemies")
	}
}

func TestAViewSeesOnlyWhatIsInsideItNearestTheCenterFirst(t *testing.T) {
	a := newArena(t, 0)
	center := place(t, a, 1000, 1000)
	margin := place(t, a, 1500+150, 1000)
	place(t, a, 2500, 1000)
	a.peer.troops[enemy] = Troop{ID: enemy, X: 1100, Y: 1000, HP: maxHP}
	a.peer.troops[enemy+1] = Troop{ID: enemy + 1, X: 1050, Y: 1000}
	a.battle.aceID = margin.ID

	f := a.view(View{X: 500, Y: 700, W: 1000, H: 600})

	ids := make([]uint32, len(f.Troops))
	for i, troop := range f.Troops {
		ids[i] = troop.ID
	}
	if len(ids) != 3 || ids[0] != center.ID || ids[1] != enemy || ids[2] != margin.ID {
		t.Fatalf("troops %v, want the center, the living Crustacean, then the one in the margin", ids)
	}
	if f.Ace != margin.ID {
		t.Fatalf("ace %d, want %d", f.Ace, margin.ID)
	}
}

func TestAMessageBudgetAllowsABurstThenRefillsAtSixtyASecond(t *testing.T) {
	start := time.Unix(1_000, 0)
	spendAll := func(b *budget, now time.Time) int {
		spent := 0
		for b.spend(now) {
			spent++
		}

		return spent
	}

	b := newBudget(start)
	if got := spendAll(&b, start); got != 200 {
		t.Fatalf("a full budget allowed %d messages at once, want 200", got)
	}
	if got := spendAll(&b, start.Add(time.Second)); got != 60 {
		t.Fatalf("an empty budget refilled %d messages in a second, want 60", got)
	}
	if got := spendAll(&b, start.Add(time.Hour)); got != 200 {
		t.Fatalf("an hour idle allowed %d messages at once, want at most the 200 burst", got)
	}
}
