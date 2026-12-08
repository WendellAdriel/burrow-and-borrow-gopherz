package arena

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"testing"
	"time"
)

// Expected numbers come from the class table in protocol/PROTOCOL.md.

// placeAs adds a troop of the class with no goroutine and no spawn protection.
func placeAs(t *testing.T, a *Arena, class uint8, x, y float64) *Fighter {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.nextID++
	p := newFighter(a.nextID, false)
	p.Class = class
	p.x, p.y, p.hp, p.alive, p.bornAt, p.nextFireAt = x, y, classOf(class).HP, true, a.now, a.now
	a.troops[p.ID] = p
	a.battle.fielded(p)

	return p
}

// fireAt sends the arena a Crustacean bullet of the class at the troop from 100 units to its right.
func fireAt(a *Arena, p *Fighter, class uint8, dy float64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.nextBullet++
	a.receive(LinkTick{Troops: []Troop{}, Events: []Event{{
		Type: EventBullet, BulletID: CrustaceanBit | a.nextBullet, ShooterID: enemy,
		X: p.x + 100, Y: p.y + dy, Angle: math.Pi, Class: class,
	}}})
}

func TestEachClassSpawnsWithItsHPAndWalksAtItsSpeed(t *testing.T) {
	for class, want := range map[uint8]struct {
		hp   uint8
		walk float64
	}{ClassGrunt: {100, 260}, ClassHeavy: {250, 170}, ClassScout: {50, 360}, ClassSniper: {80, 220}, ClassMedic: {100, 260}} {
		a := newArena(t, 0)
		a.mu.Lock()
		p := a.add(class, false)
		p.x, p.y, p.protectedUntil = lane[0], lane[1], 0
		a.mu.Unlock()
		if p.hp != want.hp || p.Class != class {
			t.Fatalf("%s spawned with %d HP as class %d, want %d HP", classOf(class).Name, p.hp, p.Class, want.hp)
		}
		p.SetInput(Input{MovePower: 255})

		run(a, 1)

		if !near(p.x, lane[0]+want.walk) {
			t.Fatalf("%s walked to x %v, want %v", classOf(class).Name, p.x, lane[0]+want.walk)
		}
	}
}

func TestABulletHitsWithItsShootersDamageAgainstTheVictimsSize(t *testing.T) {
	a := newArena(t, 0)
	grunt := placeAs(t, a, ClassGrunt, lane[0], lane[1])
	heavy := placeAs(t, a, ClassHeavy, lane[0]+600, lane[1])

	fireAt(a, grunt, ClassSniper, 0)
	// 30 units off center passes a grunt (radius 20) and hits a heavy (radius 40).
	fireAt(a, grunt, ClassGrunt, 30)
	fireAt(a, heavy, ClassGrunt, 30)
	run(a, 0.25)

	if grunt.hp != 40 || heavy.hp != 230 {
		t.Fatalf("grunt %d HP and heavy %d HP, want 40 after a sniper hit and 230 after a grunt hit", grunt.hp, heavy.hp)
	}
}

func TestABulletStopsAtItsShootersRange(t *testing.T) {
	a := newArena(t, 0)
	a.mu.Lock()
	a.receive(LinkTick{Events: []Event{{Type: EventBullet, BulletID: CrustaceanBit | 1, ShooterID: enemy, X: lane[0], Y: lane[1], Class: ClassScout}}})
	a.mu.Unlock()

	run(a, 0.75)
	if len(a.bullets) != 1 {
		t.Fatal("a scout bullet stopped before 700 units")
	}
	run(a, 0.05)
	if len(a.bullets) != 0 {
		t.Fatal("a scout bullet flew past 700 units")
	}
}

func TestAHeavyTakesThirteenGruntHitsAndAScoutThree(t *testing.T) {
	for _, c := range []struct {
		class uint8
		hits  int
	}{{ClassHeavy, 13}, {ClassScout, 3}} {
		a := newArena(t, 0)
		p := placeAs(t, a, c.class, lane[0], lane[1])
		for hit := 1; hit <= c.hits; hit++ {
			fireAt(a, p, ClassGrunt, 0)
			run(a, 0.15)
			if p.alive != (hit < c.hits) {
				t.Fatalf("%s alive %v after %d hits, want it to die on hit %d", classOf(c.class).Name, p.alive, hit, c.hits)
			}
		}
	}
}

func TestAMedicHealsAlliesInRangeUpToTheirMaxButNeverItself(t *testing.T) {
	a := newArena(t, 0)
	medic := placeAs(t, a, ClassMedic, lane[0], lane[1])
	placeAs(t, a, ClassMedic, lane[0]+50, lane[1]+60)
	inRange := placeAs(t, a, ClassHeavy, lane[0]+140, lane[1])
	far := placeAs(t, a, ClassGrunt, lane[0]+400, lane[1])
	full := placeAs(t, a, ClassScout, lane[0], lane[1]+100)
	alone := placeAs(t, a, ClassMedic, open[0], open[1]+2000)
	medic.hp, inRange.hp, far.hp, full.hp, alone.hp = 50, 100, 50, 48, 50

	run(a, 2)

	// The other Medic heals the first one, two Medics heal at one Medic's rate.
	if medic.hp != 60 || inRange.hp != 110 || far.hp != 50 || full.hp != 50 {
		t.Fatalf("medic %d, near %d, far %d, full %d HP, want 60, 110, 50 and the scout held at its 50", medic.hp, inRange.hp, far.hp, full.hp)
	}
	if alone.hp != 50 {
		t.Fatalf("a lone medic healed itself to %d HP", alone.hp)
	}
}

// newClasses lists the classes of the troops added since the ID after, in the order they came.
func newClasses(a *Arena, after uint32) []uint8 {
	var ids []uint32
	for id := range a.troops {
		if id > after {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	got := make([]uint8, len(ids))
	for i, id := range ids {
		got[i] = a.troops[id].Class
	}

	return got
}

func TestTheClassRotationContinuesThroughRefillsAndRestartsEachBattle(t *testing.T) {
	a, c := newArenaAt(t, 20, time.Date(2026, 12, 7, 14, 59, 0, 0, time.UTC))
	run(a, 0.05)
	a.mu.Lock()
	last := a.nextID
	for _, p := range a.troops {
		if p.Class == ClassScout {
			p.alive = false
			a.died(p)
		}
	}
	a.mu.Unlock()
	run(a, 0.1)

	if got := newClasses(a, last); !slices.Equal(got, []uint8{ClassGrunt, ClassHeavy}) {
		t.Fatalf("refill classes %v, want the rotation's next two: grunt, heavy", got)
	}

	a.mu.Lock()
	last = a.nextID
	a.mu.Unlock()
	c.now = c.now.Add(time.Minute)
	a.Step()
	if got := newClasses(a, last); len(got) != 20 || !slices.Equal(got[:3], []uint8{ClassGrunt, ClassHeavy, ClassGrunt}) {
		t.Fatalf("new battle classes %v, want 20 starting grunt, heavy, grunt", got)
	}
}

func TestTheBulletSearchCoversTheLargestClass(t *testing.T) {
	largest := 0.0
	for _, c := range classes {
		largest = max(largest, c.Radius)
	}
	if maxRadius != largest {
		t.Fatalf("maxRadius %v, want the largest class radius %v", maxRadius, largest)
	}
}

func TestBaseTroopsTakeTheClassRotation(t *testing.T) {
	a := newArena(t, 20)
	run(a, 0.05)

	got := map[uint8]int{}
	for _, p := range a.troops {
		got[p.Class]++
	}
	classes := a.battle.totals.Classes
	if got[ClassGrunt] != 12 || got[ClassHeavy] != 2 || got[ClassScout] != 2 || got[ClassSniper] != 2 || got[ClassMedic] != 2 {
		t.Fatalf("classes %v, want 12 grunts and 2 of each other class", got)
	}
	if classes.Grunt.Fielded != 12 || classes.Medic.Fielded != 2 {
		t.Fatalf("fielded per class %+v, want 12 grunts and 2 medics", classes)
	}
}

func TestKillsDeathsAndAcesAreCountedPerClass(t *testing.T) {
	a := newArena(t, 0)
	sniper := placeAs(t, a, ClassSniper, lane[0], lane[1])
	grunt := placeAs(t, a, ClassGrunt, lane[0]+200, lane[1])
	heavy := placeAs(t, a, ClassHeavy, lane[0]+400, lane[1])

	a.mu.Lock()
	a.scored(sniper.ID, 0)
	a.scored(sniper.ID, 0)
	a.scored(grunt.ID, 0)
	heavy.alive = false
	a.died(heavy)
	stats := a.linkStats(false)
	a.mu.Unlock()

	classes := stats.Totals.Classes
	if classes.Sniper.Kills != 2 || classes.Grunt.Kills != 1 || classes.Heavy.Deaths != 1 || classes.Heavy.Fielded != 1 {
		t.Fatalf("per class %+v, want 2 sniper kills, 1 grunt kill and 1 heavy death", classes)
	}
	aces := stats.ClassAces
	if aces.Sniper == nil || aces.Sniper.ID != sniper.ID || aces.Sniper.Class != "sniper" || aces.Grunt == nil || aces.Grunt.ID != grunt.ID || aces.Heavy != nil {
		t.Fatalf("class aces %+v, want the sniper and the grunt and no heavy", aces)
	}
	if stats.Ace.ID != sniper.ID || stats.Ace.Class != "sniper" {
		t.Fatalf("ace %+v, want the sniper", stats.Ace)
	}
}

func TestOurBulletsTellThePeerTheirClassAndFlags(t *testing.T) {
	a := newArena(t, 0)
	p := placeAs(t, a, ClassSniper, lane[0], lane[1])
	p.rapidUntil = 100
	link(t, a)
	p.SetInput(Input{Fire: true})

	run(a, 0.05)

	bullets := sent(a, EventBullet)
	if len(bullets) != 1 || bullets[0].Class != ClassSniper || bullets[0].Flags&FlagRapid == 0 {
		t.Fatalf("bullets %+v, want one sniper bullet with the rapid flag", bullets)
	}
}

func TestASnipersGoroutineBurstFliesAsGruntBullets(t *testing.T) {
	a := newArena(t, 0)
	p := placeAs(t, a, ClassSniper, lane[0], lane[1])
	link(t, a)
	p.SetInput(Input{Fire: true, Special: true})

	run(a, 0.05)

	snipers, grunts := 0, 0
	for _, b := range sent(a, EventBullet) {
		switch b.Class {
		case ClassSniper:
			snipers++
		case ClassGrunt:
			grunts++
		}
	}
	if snipers != 1 || grunts != burstBullets {
		t.Fatalf("%d sniper and %d grunt bullets, want 1 and %d", snipers, grunts, burstBullets)
	}
	stored := 0
	for _, b := range a.bullets {
		if b.class == ClassGrunt {
			stored++
		}
	}
	if stored != burstBullets {
		t.Fatalf("%d grunt bullets stored, want %d so their range matches the peer's", stored, burstBullets)
	}
}

func TestAMedicWalksToAHurtAllyAndASniperKeepsItsDistance(t *testing.T) {
	a := newArena(t, 0)
	medic := placeAs(t, a, ClassMedic, lane[0], lane[1])
	hurt := placeAs(t, a, ClassGrunt, lane[0], lane[1]+400)
	hurt.hp = 40

	input, wander := a.decide(medic)
	if wander || input.MovePower == 0 || !near(input.MoveAngle, math.Pi/2) {
		t.Fatalf("medic input %+v wander %v, want a walk straight down to the hurt ally", input, wander)
	}

	sniper := placeAs(t, a, ClassSniper, 3000, 2500)
	grunt := placeAs(t, a, ClassGrunt, 3000, 2600)
	a.peer.troops[enemy] = Troop{ID: enemy, X: 3800, Y: 2500, HP: maxHP}

	if input, _ := a.decide(sniper); !input.Fire || near(input.MoveAngle, input.AimAngle) {
		t.Fatalf("sniper input %+v, want it firing while stepping aside 800 units out", input)
	}
	if input, _ := a.decide(grunt); !input.Fire || !near(input.MoveAngle, input.AimAngle) {
		t.Fatalf("grunt input %+v, want it charging at 800 units", input)
	}
}

func TestEachClassWaitsItsOwnTimePerAddress(t *testing.T) {
	a, c := newArenaAt(t, 0, time.Date(2026, 12, 7, 14, 30, 0, 0, time.UTC))
	a.config.MaxTroops = 100
	for _, class := range []uint8{ClassGrunt, ClassHeavy, ClassScout, ClassSniper, ClassMedic} {
		troop, err := a.Reinforce("10.0.0.1", class)
		if err != nil || troop.Class != class || troop.HP != classOf(class).HP {
			t.Fatalf("first %s: %+v, %v, want one added right away with its HP", classOf(class).Name, troop, err)
		}
	}

	c.now = c.now.Add(time.Second)
	for class, want := range map[uint8]time.Duration{ClassGrunt: 0, ClassScout: time.Second, ClassSniper: 2 * time.Second, ClassMedic: 2 * time.Second, ClassHeavy: 4 * time.Second} {
		_, err := a.Reinforce("10.0.0.1", class)
		var wait *WaitError
		if want == 0 && err != nil || want > 0 && (!errors.As(err, &wait) || wait.RetryAfter != want) {
			t.Fatalf("%s a second later: %v, want a wait of %v", classOf(class).Name, err, want)
		}
	}
}

func TestASideFieldsAtMostTwentyHeaviesAndARefusedAddStartsNoWait(t *testing.T) {
	a, c := newArenaAt(t, 0, time.Date(2026, 12, 7, 14, 30, 0, 0, time.UTC))
	a.config.MaxTroops = 100
	for i := range 20 {
		if _, err := a.Reinforce(fmt.Sprintf("10.0.0.%d", i), ClassHeavy); err != nil {
			t.Fatalf("heavy %d: %v", i+1, err)
		}
	}

	if _, err := a.Reinforce("10.0.1.1", ClassHeavy); !errors.Is(err, ErrClassFull) {
		t.Fatalf("21st heavy: %v, want ErrClassFull", err)
	}
	if _, err := a.Reinforce("10.0.1.1", ClassGrunt); err != nil {
		t.Fatalf("a grunt from the refused address: %v, want it added", err)
	}
	a.mu.Lock()
	for _, p := range a.troops {
		if p.Class == ClassHeavy {
			p.alive = false

			break
		}
	}
	a.mu.Unlock()
	c.now = c.now.Add(time.Millisecond)
	if _, err := a.Reinforce("10.0.1.1", ClassHeavy); err != nil {
		t.Fatalf("a heavy after one died, from the address refused before: %v, want it added with no wait", err)
	}
}
