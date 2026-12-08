package arena

import (
	"slices"
	"testing"
	"time"
)

// Arenas take turns by the UTC hour: on 2026-12-07 14:00 is the forest, 15:00 the desert, 16:00
// the snow and 17:00 the swamp.

// onArena swaps the battlefield for another arena's map, as the hour would.
func onArena(t *testing.T, a *Arena, name string) {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.load(name); err != nil {
		t.Fatal(err)
	}
}

// zoneOf is the first zone of the kind on the Gopherz half of the arena's map.
func zoneOf(t *testing.T, a *Arena, kind string) Zone {
	t.Helper()
	for _, z := range a.world.Zones {
		if z.Kind == kind && z.X < a.world.Width/2 {
			return z
		}
	}
	t.Fatalf("%s has no %s zone", a.world.Arena, kind)

	return Zone{}
}

func TestAtTheHourTheNextBattleLoadsTheNextArena(t *testing.T) {
	a, c := newArenaAt(t, 20, time.Date(2026, 12, 7, 14, 59, 59, 0, time.UTC))
	link(t, a)
	a.Step()
	if a.world.Arena != "forest" {
		t.Fatalf("arena %q at 14:59, want forest", a.world.Arena)
	}

	c.now = c.now.Add(time.Second)
	a.Step()

	a.mu.Lock()
	defer a.mu.Unlock()
	desert, _ := LoadMap("desert")
	if a.world.Arena != "desert" || a.merged().Arena != "desert" {
		t.Fatalf("arena %q, want desert after 15:00", a.world.Arena)
	}
	if spot := a.powerUps[0]; spot.x != desert.PowerUps[0].X || spot.y != desert.PowerUps[0].Y || !spot.waiting {
		t.Fatalf("first power-up %+v, want the desert's waiting at %+v", spot, desert.PowerUps[0])
	}
	if theirs := a.peer.powerUps[0]; theirs.x != desert.PowerUps[1].X || !theirs.waiting {
		t.Fatalf("Crustaceanz power-up %+v, want the desert's, waiting", theirs)
	}
	zone := desert.Spawns[string(FactionGopherz)]
	for _, p := range a.troops {
		if p.x < zone.X || p.x > zone.X+zone.W || p.y < zone.Y || p.y > zone.Y+zone.H {
			t.Fatalf("troop at (%v, %v), want inside the desert's spawn zone %+v", p.x, p.y, zone)
		}
	}
}

func TestOnIceATroopSpeedsUpSlowlyAndSlidesAfterItStops(t *testing.T) {
	a := newArena(t, 0)
	onArena(t, a, "snow")
	ice := zoneOf(t, a, "ice")
	p := place(t, a, ice.X+40, ice.Y+ice.H/2)
	p.SetInput(Input{MovePower: 255})

	run(a, 0.2)
	if moved := p.x - (ice.X + 40); moved >= 26 {
		t.Fatalf("moved %v in 0.2 s on ice, want under half the 52 units on ground", moved)
	}
	run(a, 0.8)
	stoppedAt := p.x
	p.SetInput(Input{})
	run(a, 0.5)
	if slid := p.x - stoppedAt; slid < 50 {
		t.Fatalf("slid %v units in 0.5 s after stopping, want at least 50", slid)
	}
	if p.x > ice.X+ice.W {
		t.Fatal("the troop slid off the ice zone; the test's numbers are off")
	}
}

func TestInWaterATroopWadesAtHalfSpeed(t *testing.T) {
	a := newArena(t, 0)
	onArena(t, a, "swamp")
	water := zoneOf(t, a, "water")
	start := water.X + water.W/2 - 40
	p := place(t, a, start, water.Y+water.H/2)
	p.SetInput(Input{MovePower: 255})

	run(a, 0.5)

	if !near(p.x-start, 260*0.5*0.5) {
		t.Fatalf("moved %v in 0.5 s of water, want 65", p.x-start)
	}
}

// sees reports whether a grunt at the open spot fights an enemy 600 units to its right, past half
// of its 900 sight.
func sees(t *testing.T, a *Arena) bool {
	t.Helper()
	bot := place(t, a, open[0], open[1])
	a.mu.Lock()
	defer a.mu.Unlock()
	a.peer.troops[enemy] = Troop{ID: enemy, X: open[0] + 600, Y: open[1], HP: 100}
	input, _ := a.fight(bot)

	return input.Fire
}

func TestFogAndSandstormsHalveBotSight(t *testing.T) {
	forest := newArena(t, 0)
	swamp := newArena(t, 0)
	onArena(t, swamp, "swamp")
	storm, _ := newArenaAt(t, 0, time.Date(2026, 12, 7, 15, 1, 30, 0, time.UTC))
	calm, _ := newArenaAt(t, 0, time.Date(2026, 12, 7, 15, 3, 30, 0, time.UTC))

	got := []bool{sees(t, forest), sees(t, swamp), sees(t, storm), sees(t, calm)}
	if want := []bool{true, false, false, true}; !slices.Equal(got, want) {
		t.Fatalf("forest, fog, sandstorm, calm desert see 600 units: %v, want %v", got, want)
	}
	if storm.world.Arena != "desert" || !storm.merged().Sandstorm || calm.merged().Sandstorm {
		t.Fatal("the desert's battle doesn't say when the sandstorm blows")
	}
}
