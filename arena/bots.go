package arena

import (
	"math"
	"math/rand/v2"
)

const (
	botLookAhead  = 60.0
	botWanderTime = 2.0
	// burstRange and burstCrowd: a Gopher uses Goroutine Burst with this many enemies this close.
	burstRange = 500.0
	burstCrowd = 3
	// powerUpReach is how far a troop with no enemy in sight walks to a power-up.
	powerUpReach = 400.0
	// medicFollow is how close a Medic walks to the hurt ally it follows, well inside healRange.
	medicFollow = 80.0
)

// runBot is a troop's goroutine: after every step it picks a target, then walks and shoots.
func (a *Arena) runBot(bot *Fighter) {
	heading := rand.Float64() * 2 * math.Pi
	turnAt := 0.0

	for {
		select {
		case <-bot.done:
			return
		case <-bot.wake:
		}

		a.mu.RLock()
		input, wander := a.decide(bot)
		if wander {
			if a.now >= turnAt || a.world.blocked(bot.x+math.Cos(heading)*botLookAhead, bot.y+math.Sin(heading)*botLookAhead, classOf(bot.Class).Radius) {
				heading = a.freeHeading(bot, input.MoveAngle)
				turnAt = a.now + botWanderTime*(0.5+rand.Float64())
			}
			input.MoveAngle, input.AimAngle = heading, heading
		}
		a.mu.RUnlock()

		bot.SetInput(input)
	}
}

// decide fights the nearest enemy in its class's sight. With none in sight, it walks to a power-up
// nearby, or marches toward the nearest enemy anywhere, and reports that the bot should steer
// around obstacles on its way. A Medic walks to the nearest hurt ally in sight instead, still
// shooting. The caller holds a lock.
func (a *Arena) decide(bot *Fighter) (Input, bool) {
	input, wander := a.fight(bot)
	if bot.Class != ClassMedic {
		return input, wander
	}
	if heading, ok := a.nearestHurtAlly(bot); ok {
		input.MoveAngle, input.MovePower = heading, 255
		if !input.Fire {
			input.AimAngle = heading
		}

		return input, false
	}

	return input, wander
}

func (a *Arena) fight(bot *Fighter) (Input, bool) {
	class := classOf(bot.Class)
	nearest, aim, crowd := math.Inf(1), 0.0, 0
	for _, enemy := range a.peer.troops {
		if enemy.HP == 0 {
			continue
		}
		d := math.Hypot(enemy.X-bot.x, enemy.Y-bot.y)
		if d < burstRange {
			crowd++
		}
		if d < nearest {
			nearest, aim = d, math.Atan2(enemy.Y-bot.y, enemy.X-bot.x)
		}
	}

	if nearest < a.sight(class) {
		input := Input{Fire: true, Special: crowd >= burstCrowd, AimAngle: aim, MoveAngle: aim, MovePower: 255}
		if nearest < class.KeepAway {
			input.MoveAngle = aim + math.Pi/2
		}

		return input, false
	}
	if heading, ok := a.nearestPowerUp(bot); ok {
		return Input{MoveAngle: heading, MovePower: 255, AimAngle: heading}, true
	}
	if !math.IsInf(nearest, 1) {
		return Input{MoveAngle: aim, MovePower: 255, AimAngle: aim}, true
	}

	// Nobody to fight: drift toward the other side's half.
	return Input{MoveAngle: 0, MovePower: 255}, true
}

// nearestHurtAlly heads for the closest ally in sight short of its HP, unless already within
// medicFollow of it.
func (a *Arena) nearestHurtAlly(bot *Fighter) (float64, bool) {
	sight := a.sight(classOf(bot.Class))
	best, heading := sight, 0.0
	for _, ally := range a.troops {
		if ally == bot || !ally.alive || ally.hp >= classOf(ally.Class).HP {
			continue
		}
		if d := math.Hypot(ally.x-bot.x, ally.y-bot.y); d < best {
			best, heading = d, math.Atan2(ally.y-bot.y, ally.x-bot.x)
		}
	}

	return heading, best < sight && best > medicFollow
}

// sight is how far a bot of the class sees enemies and allies, halved in fog and sandstorms. The
// caller holds a lock.
func (a *Arena) sight(class Class) float64 {
	if a.world.Fog || a.sandstorm() {
		return class.Sight * hazeSight
	}

	return class.Sight
}

// sandstorm reports whether the desert's sandstorm blows now, by the wall clock.
func (a *Arena) sandstorm() bool {
	return a.world.Sandstorm && math.Mod(a.seconds(), stormEvery) < stormFor
}

// nearestPowerUp heads for the closest waiting power-up within powerUpReach, on either half.
func (a *Arena) nearestPowerUp(bot *Fighter) (float64, bool) {
	best, heading := powerUpReach, 0.0
	for _, spots := range [][]powerUp{a.powerUps, a.peer.powerUps} {
		for _, spot := range spots {
			if d := math.Hypot(spot.x-bot.x, spot.y-bot.y); spot.waiting && d < best {
				best, heading = d, math.Atan2(spot.y-bot.y, spot.x-bot.x)
			}
		}
	}

	return heading, best < powerUpReach
}

// freeHeading turns toward a direction near want with no obstacle just ahead.
func (a *Arena) freeHeading(bot *Fighter, want float64) float64 {
	for i := range 8 {
		candidate := want + (rand.Float64()-0.5)*math.Pi*float64(i+1)/4
		if !a.world.blocked(bot.x+math.Cos(candidate)*botLookAhead, bot.y+math.Sin(candidate)*botLookAhead, classOf(bot.Class).Radius) {
			return candidate
		}
	}

	return want + math.Pi
}
