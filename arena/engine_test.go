package arena

import (
	"cmp"
	"errors"
	"math"
	"slices"
	"testing"
	"time"
)

// Expected numbers come from the v1 rules: radius 20, speed 260/s, bullets 900/s for 900 units,
// 20 damage, a shot every 250 ms (125 ms with Rapid Fire), and a 15 s special cooldown.

const enemy = CrustaceanBit | 7

func newArena(t *testing.T, bots int) *Arena {
	t.Helper()
	a := New(Config{BotsPerSide: bots, MaxPlayers: 10, MaxPerAddress: 5})
	t.Cleanup(a.Close)

	return a
}

func join(t *testing.T, a *Arena, x, y float64) *Fighter {
	t.Helper()
	p, err := a.Join("Ada")
	if err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	p.x, p.y = x, y
	a.mu.Unlock()

	return p
}

// run steps the world at the real tick rate for the given number of seconds.
func run(a *Arena, seconds float64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for range int(math.Round(seconds * TickRate)) {
		a.advance(1.0 / TickRate)
	}
}

func near(got, want float64) bool { return math.Abs(got-want) < 1e-6 }

func TestPlayersWalkAtTheirSpeedAndStopAtWallsAndEdges(t *testing.T) {
	a := newArena(t, 0)
	walker := join(t, a, 1100, 1250)
	edge := join(t, a, 100, 1000)
	wall := join(t, a, 500, 500)
	walker.SetInput(Input{MovePower: 255})
	edge.SetInput(Input{MoveAngle: math.Pi, MovePower: 255})
	wall.SetInput(Input{MovePower: 255})

	run(a, 1)

	if !near(walker.x, 1360) || !near(walker.y, 1250) {
		t.Fatalf("walker at (%v, %v), want (1360, 1250)", walker.x, walker.y)
	}
	if !near(edge.x, 20) {
		t.Fatalf("edge walker at x %v, want 20", edge.x)
	}
	if !near(wall.x, 580) {
		t.Fatalf("wall walker at x %v, want 580 against the wall at 600", wall.x)
	}
}

func TestSpeedMakesPlayersFortyPercentFaster(t *testing.T) {
	a := newArena(t, 0)
	p := join(t, a, 1100, 1250)
	p.speedUntil = 100
	p.SetInput(Input{MovePower: 255})

	run(a, 1)

	if !near(p.x, 1100+364) {
		t.Fatalf("x %v, want 1464", p.x)
	}
}

func TestBulletsStopAtObstaclesAndExpireAtTheirRange(t *testing.T) {
	a := newArena(t, 0)
	walled := join(t, a, 500, 500)
	open := join(t, a, 1100, 850)
	walled.SetInput(Input{Fire: true})
	open.SetInput(Input{Fire: true})
	run(a, 0.05)
	walled.SetInput(Input{})
	open.SetInput(Input{})

	if len(a.bullets) != 2 {
		t.Fatalf("%d bullets after firing, want 2", len(a.bullets))
	}

	run(a, 0.05)
	if len(a.bullets) != 1 || a.bullets[0].shooter != open.ID {
		t.Fatalf("bullets %+v, want only the open lane's after the wall at x 600", a.bullets)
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
	shooter := join(t, a, 1100, 850)
	teammate := join(t, a, 1300, 850)
	teammate.protectedUntil = 0
	shooter.SetInput(Input{Fire: true})

	run(a, 0.5)

	if teammate.hp != maxHP {
		t.Fatalf("teammate hp %d, want %d", teammate.hp, maxHP)
	}
}

func TestFireRateIsEnforced(t *testing.T) {
	for _, c := range []struct {
		name  string
		rapid bool
		shots uint32
	}{{"normal", false, 4}, {"rapid fire", true, 8}} {
		t.Run(c.name, func(t *testing.T) {
			a := newArena(t, 0)
			p := join(t, a, 1100, 850)
			if c.rapid {
				p.rapidUntil = 100
			}
			p.SetInput(Input{Fire: true})

			run(a, 1)

			if a.nextBullet != c.shots {
				t.Fatalf("%d shots in a second, want %d", a.nextBullet, c.shots)
			}
		})
	}
}

func TestGoroutineBurstFiresTwelveBulletsEveryFifteenSeconds(t *testing.T) {
	a := newArena(t, 0)
	p := join(t, a, 1500, 1600)
	p.SetInput(Input{Special: true})

	run(a, 0.05)
	if a.nextBullet != burstBullets {
		t.Fatalf("%d bullets after the special, want %d", a.nextBullet, burstBullets)
	}

	run(a, 14.95)
	if a.nextBullet != burstBullets {
		t.Fatalf("%d bullets before the cooldown ended, want %d", a.nextBullet, burstBullets)
	}

	run(a, 0.05)
	if a.nextBullet != 2*burstBullets {
		t.Fatalf("%d bullets after the cooldown, want %d", a.nextBullet, 2*burstBullets)
	}
}

func TestPowerUpsLastEightSecondsAndComeBackAfterTwenty(t *testing.T) {
	a := newArena(t, 0)
	p := join(t, a, 450, 1000)

	run(a, 0.05)
	if !active(a.now, p.speedUntil) || a.powerUps[0].waiting {
		t.Fatal("standing on the speed power-up didn't pick it up")
	}
	a.mu.Lock()
	p.x = 300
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

func TestOnlyEvenPowerUpsBelongToGopherz(t *testing.T) {
	a := newArena(t, 0)

	for _, spot := range a.powerUps {
		if spot.id%2 != 0 {
			t.Fatalf("Gopherz owns power-up %d", spot.id)
		}
	}
	if len(a.powerUps) != 3 {
		t.Fatalf("%d power-ups, want 3", len(a.powerUps))
	}
}

func TestEnemyBulletsKillAndPlayersRespawnProtected(t *testing.T) {
	a := newArena(t, 0)
	p := join(t, a, 1500, 1600)
	run(a, spawnProtection)

	for range 5 {
		a.mu.Lock()
		a.spawnBullet(enemy, p.x+100, p.y, math.Pi)
		a.mu.Unlock()
		run(a, 0.15)
	}
	if p.alive || p.hp != 0 {
		t.Fatalf("alive %v with hp %d after five hits, want dead", p.alive, p.hp)
	}

	run(a, 2.9)
	if p.alive {
		t.Fatal("respawned before 3 s")
	}
	run(a, 0.1)
	if !p.alive || p.hp != maxHP || p.flags(a.now)&FlagProtected == 0 {
		t.Fatalf("alive %v hp %d flags %b, want alive, full, and protected", p.alive, p.hp, p.flags(a.now))
	}

	a.mu.Lock()
	a.spawnBullet(enemy, p.x+100, p.y, math.Pi)
	a.mu.Unlock()
	run(a, 0.15)
	if p.hp != maxHP {
		t.Fatalf("hp %d while protected, want %d", p.hp, maxHP)
	}

	run(a, 1.9)
	a.mu.Lock()
	a.spawnBullet(enemy, p.x+100, p.y, math.Pi)
	a.mu.Unlock()
	run(a, 0.15)
	if p.hp != maxHP-bulletDamage {
		t.Fatalf("hp %d after protection ended, want %d", p.hp, maxHP-bulletDamage)
	}
}

func TestBotsFillTheSideAndLeaveForHumans(t *testing.T) {
	a := newArena(t, 3)

	run(a, 0.05)
	if got := a.count(true); got != 3 {
		t.Fatalf("%d bots, want 3", got)
	}

	join(t, a, 1500, 1600)
	run(a, 0.05)
	if got := a.count(true); got != 2 {
		t.Fatalf("%d bots after a human joined, want 2", got)
	}
}

func TestAFrameListsTheReceivingPlayerFirstThenTheNearest(t *testing.T) {
	a := newArena(t, 0)
	far := join(t, a, 2500, 1600)
	me := join(t, a, 1500, 1600)
	close := join(t, a, 1600, 1600)
	run(a, 0.05)

	a.mu.RLock()
	f := a.view(me)
	a.mu.RUnlock()

	if len(f.Players) != 3 || f.Players[0].ID != me.ID || f.Players[1].ID != close.ID || f.Players[2].ID != far.ID {
		t.Fatalf("players %+v, want me, close, far", f.Players)
	}
	if f.Special != 0 || f.Respawn != 0 || len(f.PowerUps) != 3 {
		t.Fatalf("frame %+v, want a ready special, no respawn, three power-ups", f)
	}
}

func TestJoinNamesAreCleaned(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"  Ada  ", "Ada"},
		{"   ", ""},
		{"aaaaaaaaaaaaaaaë", "aaaaaaaaaaaaaaa"},
		{"sh1t head", ""},
		{"f u c k", ""},
		{"fu2ck", ""},
		{"Push It", "Push It"},
		{"Scunthorpe", "Scunthorpe"},
		{"Kevin's big dicky", ""},
	} {
		if got := CleanName(c.in); got != c.want {
			t.Errorf("CleanName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestAJoinWithNoUsableNameIsRefusedAndHoldsNoSeat(t *testing.T) {
	a := New(Config{BotsPerSide: 2, MaxPlayers: 1, MaxPerAddress: 5})
	t.Cleanup(a.Close)

	for _, name := range []string{"", "   ", "\x00\x01", "sh1t head"} {
		if _, err := a.Join(name); !errors.Is(err, ErrNoName) {
			t.Fatalf("Join(%q) = %v, want ErrNoName", name, err)
		}
	}
	if _, err := a.Join("Ada"); err != nil {
		t.Fatalf("Join(Ada) after the refusals = %v, want a seat", err)
	}
}

func TestTheNameFilterAgreesWithEveryRepo(t *testing.T) {
	vectors := load[struct {
		Cases []struct {
			Name      string `json:"name"`
			Offensive bool   `json:"offensive"`
		} `json:"cases"`
	}](t, "names.json")
	for _, c := range vectors.Cases {
		if got := isOffensive(c.Name); got != c.Offensive {
			t.Errorf("isOffensive(%q) = %v, want %v", c.Name, got, c.Offensive)
		}
	}
}

func TestALongStepCannotCarryAPlayerThroughAWall(t *testing.T) {
	a := newArena(t, 0)
	p := join(t, a, 580, 500)
	p.speedUntil = 100
	p.SetInput(Input{MovePower: 255})

	a.mu.Lock()
	a.advance(0.25)
	a.mu.Unlock()

	if p.x > 580 {
		t.Fatalf("x %v, want the player held at 580 by the wall at 600", p.x)
	}
}

func TestHoldingFireThroughDeathDoesNotBurstOnRespawn(t *testing.T) {
	a := newArena(t, 0)
	p := join(t, a, 1500, 1600)
	run(a, spawnProtection)
	p.SetInput(Input{Fire: true})
	for range 5 {
		a.mu.Lock()
		a.spawnBullet(enemy, p.x+100, p.y, math.Pi)
		a.mu.Unlock()
		run(a, 0.15)
	}
	run(a, respawnDelay)
	if !p.alive {
		t.Fatal("not respawned")
	}

	before := a.nextBullet
	run(a, 1)

	if shots := a.nextBullet - before; shots != 4 {
		t.Fatalf("%d shots in the first second after respawn, want 4", shots)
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

func TestMeasureHandsNamedHumansOfBothFactionsToTheHallOfFame(t *testing.T) {
	var recorded []Leader
	a := New(Config{BotsPerSide: 2, MaxPlayers: 10, MaxPerAddress: 5, Record: func(l Leader) { recorded = append(recorded, l) }})
	t.Cleanup(a.Close)
	ada, err := a.Join("Ada")
	if err != nil {
		t.Fatal(err)
	}
	a.Step()
	a.mu.Lock()
	ada.score = 31
	a.peer.scores = []LinkScore{
		{ID: CrustaceanBit | 1, Name: "Ferris", Score: 12},
		{ID: CrustaceanBit | 3, Name: "Ferris #3", Score: 50, Bot: true},
	}
	a.mu.Unlock()

	if err := a.Measure(); err != nil {
		t.Fatal(err)
	}

	slices.SortFunc(recorded, func(x, y Leader) int { return cmp.Compare(x.Name, y.Name) })
	want := []Leader{
		{Name: "Ada", Faction: FactionGopherz, Score: 31},
		{Name: "Ferris", Faction: FactionCrustaceanz, Score: 12},
	}
	if !slices.Equal(recorded, want) {
		t.Fatalf("recorded %+v, want %+v", recorded, want)
	}
}
