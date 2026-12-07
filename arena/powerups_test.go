package arena

import (
	"math"
	"testing"
	"time"
)

// The power-up and airdrop rules from protocol/PROTOCOL.md: a medkit heals 50, damage doubles a
// bullet's damage for 8 s, an overshield absorbs the next 40 damage, a rally banner gives allies
// within 400 units Speed for 4 s, and a ricochet bullet bounces once.

func applied(a *Arena, p *Fighter, kind uint8) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.apply(p, kind)
	if kind == powerUpRally {
		a.rally(p)
	}
}

// shootWith fires a Crustacean grunt bullet with the flags at the troop from 100 units to its right.
func shootWith(a *Arena, p *Fighter, flags uint8) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.nextBullet++
	a.bullets = append(a.bullets, bullet{id: CrustaceanBit | a.nextBullet, shooter: enemy, faction: 1, flags: flags, x: p.x + 100, y: p.y, angle: math.Pi})
}

func TestAMedkitHealsFiftyUpToTheClassHP(t *testing.T) {
	a := newArena(t, 0)
	grunt := place(t, a, lane[0], lane[1])
	heavy := placeAs(t, a, ClassHeavy, open[0], open[1])
	grunt.hp, heavy.hp = 30, 180

	applied(a, grunt, powerUpMedkit)
	applied(a, heavy, powerUpMedkit)
	if grunt.hp != 80 || heavy.hp != 230 {
		t.Fatalf("hp %d and %d after a medkit, want 80 and 230", grunt.hp, heavy.hp)
	}

	applied(a, grunt, powerUpMedkit)
	applied(a, heavy, powerUpMedkit)
	if grunt.hp != 100 || heavy.hp != 250 {
		t.Fatalf("hp %d and %d after a second medkit, want the class HP 100 and 250", grunt.hp, heavy.hp)
	}
}

func TestDamageDoublesTheBulletsFiredInTheNextEightSeconds(t *testing.T) {
	a := newArena(t, 0)
	victim := place(t, a, lane[0], lane[1])
	shootWith(a, victim, FlagDamage)
	run(a, 0.15)
	if victim.hp != maxHP-40 {
		t.Fatalf("hp %d after a damage bullet, want %d", victim.hp, maxHP-40)
	}

	shooter := place(t, a, open[0], open[1])
	link(t, a)
	applied(a, shooter, powerUpDamage)
	shooter.SetInput(Input{Fire: true})
	run(a, 7.95)
	shooter.SetInput(Input{})
	run(a, 0.05)
	shooter.SetInput(Input{Fire: true})
	run(a, 0.05)

	bullets := sent(a, EventBullet)
	first, last := bullets[0], bullets[len(bullets)-1]
	if first.Flags&FlagDamage == 0 || bullets[len(bullets)-2].Flags&FlagDamage == 0 || last.Flags&FlagDamage != 0 {
		t.Fatalf("damage flags %08b then %08b, want set for 8 s and clear after", first.Flags, last.Flags)
	}
}

func TestAnOvershieldAbsorbsFortyDamageThenBreaks(t *testing.T) {
	a := newArena(t, 0)
	p := place(t, a, lane[0], lane[1])
	applied(a, p, powerUpOvershield)

	var hps []uint8
	var shielded []bool
	for range 3 {
		shootWith(a, p, 0)
		run(a, 0.15)
		hps = append(hps, p.hp)
		shielded = append(shielded, p.flags(a.now)&FlagOvershield != 0)
	}

	if hps[0] != 100 || hps[1] != 100 || hps[2] != 80 || !shielded[0] || shielded[1] || shielded[2] {
		t.Fatalf("hp %v and overshield %v after three 20 damage bullets, want [100 100 80] and [true false false]", hps, shielded)
	}

	applied(a, p, powerUpOvershield)
	shootWith(a, p, FlagDamage)
	run(a, 0.15)
	applied(a, p, powerUpOvershield)
	if p.hp != 80 || p.overshield != overshieldPoints {
		t.Fatalf("hp %d and overshield %d, want 80 and a fresh %d", p.hp, p.overshield, overshieldPoints)
	}
}

func TestARallyBannerGivesAlliesWithinFourHundredUnitsSpeedForFourSeconds(t *testing.T) {
	a := newArena(t, 0)
	bearer := place(t, a, lane[0], lane[1])
	near := place(t, a, lane[0]+399, lane[1])
	far := place(t, a, lane[0]+401, lane[1])
	long := place(t, a, lane[0], lane[1]+100)
	applied(a, long, powerUpSpeed)
	run(a, 1)

	applied(a, bearer, powerUpRally)
	if !active(a.now, bearer.speedUntil) || !active(a.now, near.speedUntil) || active(a.now, far.speedUntil) {
		t.Fatal("the rally banner didn't speed up exactly the bearer and the allies within 400 units")
	}
	run(a, 3.95)
	if !active(a.now, near.speedUntil) {
		t.Fatal("rally Speed wore off before 4 s")
	}
	run(a, 0.05)
	if active(a.now, near.speedUntil) || !active(a.now, long.speedUntil) {
		t.Fatal("rally Speed lasted past 4 s, or cut short a longer Speed")
	}
}

// walled replaces the map with a 1000 × 1000 box with a wall from x 600 to 700 across it.
func walled(a *Arena) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.world = Map{Width: 1000, Height: 1000, Obstacles: []Obstacle{{Kind: "rect", X: 600, Y: 0, W: 100, H: 1000}}}
	a.world.index()
}

func TestARicochetBulletBouncesOnceAtTheMirroredAngle(t *testing.T) {
	a := newArena(t, 0)
	walled(a)
	a.bullets = []bullet{
		{id: 1, shooter: 1, class: ClassGrunt, flags: FlagRicochet, x: 900, y: 500, angle: math.Pi / 6},
		{id: 2, shooter: 2, class: ClassGrunt, x: 900, y: 400, angle: math.Pi / 6},
	}

	// The right edge is 100 / cos 30° ≈ 115.5 units away, three steps of 45.
	run(a, 0.15)
	if len(a.bullets) != 1 || a.bullets[0].id != 1 {
		t.Fatalf("bullets %+v, want only the ricochet one past the edge", a.bullets)
	}
	b := a.bullets[0]
	if !near(b.angle, 5*math.Pi/6) || math.Abs(b.x-999.5) > 1e-6 || math.Abs(b.y-(500+100*math.Tan(math.Pi/6))) > 1e-6 {
		t.Fatalf("bounced to (%v, %v) at %v rad, want (999.5, 557.7) at 5π/6", b.x, b.y, b.angle)
	}

	// The wall's right face at x 700 is 299.5 / cos 30° ≈ 345.8 units on, well inside the range.
	run(a, 0.35)
	if len(a.bullets) != 1 {
		t.Fatal("the ricochet bullet stopped before the wall")
	}
	run(a, 0.1)
	if len(a.bullets) != 0 {
		t.Fatalf("bullet %+v went on past its second wall", a.bullets[0])
	}
}

func TestTheAirdropLandsEveryTenMinutesAndTheSidesTakeTurnsOwningIt(t *testing.T) {
	a, c := newArenaAt(t, 0, time.Date(2026, 12, 7, 16, 0, 0, 0, time.UTC))
	link(t, a)
	run(a, 0.05)

	ours, theirs := a.crate(airdropGopherz), a.crate(airdropCrustaceanz)
	drops := a.world.Airdrops
	if !ours.waiting || ours.x != drops[0].X || ours.y != drops[0].Y || ours.kind != powerUpRicochet {
		t.Fatalf("first drop %+v, want a waiting ricochet crate at %+v", *ours, drops[0])
	}
	crates := 0
	for _, e := range sent(a, EventSpawn) {
		if e.PowerUpID >= airdropGopherz {
			crates++
		}
	}
	if crates != 1 {
		t.Fatalf("%d crate spawns sent, want one for the Gopherz crate", crates)
	}

	// Crustaceanz's clock runs 2 s ahead, so its crate arrives before minute 10 here.
	c.now = c.now.Add(9*time.Minute + 58*time.Second)
	receive(a, LinkTick{Events: []Event{{Type: EventSpawn, PowerUpID: airdropCrustaceanz}}})
	if theirs.waiting {
		t.Fatal("the Crustaceanz crate showed before its drop landed here")
	}
	c.now = c.now.Add(2 * time.Second)
	run(a, 0.05)
	if ours.waiting || !theirs.waiting || theirs.y != drops[1].Y || theirs.kind != powerUpOvershield {
		t.Fatalf("second drop: ours waiting %v, theirs %+v, want only an overshield crate at %+v", ours.waiting, *theirs, drops[1])
	}

	c.now = c.now.Add(10 * time.Minute)
	run(a, 0.05)
	if theirs.waiting || !ours.waiting || ours.y != drops[2].Y || ours.kind != powerUpDamage {
		t.Fatalf("third drop %+v, want our damage crate at %+v with theirs gone", *ours, drops[2])
	}
	if got := a.merged().Airdrop; got == nil || got.Kind != "damage" || got.Y != drops[2].Y {
		t.Fatalf("battle airdrop %+v, want the damage crate", got)
	}
	receive(a, LinkTick{Events: []Event{{Type: EventSpawn, PowerUpID: airdropCrustaceanz}}})
	if theirs.waiting {
		t.Fatal("a late spawn for the second drop brought its crate back")
	}

	p := place(t, a, ours.x, ours.y)
	run(a, 0.05)
	if ours.waiting || !active(a.now, p.damageUntil) {
		t.Fatal("touching the crate didn't hand over its power-up")
	}
	run(a, powerUpRespawn+1)
	if ours.waiting || a.merged().Airdrop != nil {
		t.Fatal("the crate came back after a pickup")
	}
}
