package arena

import (
	"math"
	"math/rand/v2"
)

const (
	botSight      = 900.0
	botKeepAway   = 300.0
	botLookAhead  = 60.0
	botWanderTime = 2.0
	// burstRange and burstCrowd: a Gopher uses Goroutine Burst with this many enemies this close.
	burstRange = 500.0
	burstCrowd = 3
	// powerUpReach is how far a troop with no enemy in sight walks to a power-up.
	powerUpReach = 400.0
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
			if a.now >= turnAt || a.world.blocked(bot.x+math.Cos(heading)*botLookAhead, bot.y+math.Sin(heading)*botLookAhead, troopRadius) {
				heading = a.freeHeading(bot, input.MoveAngle)
				turnAt = a.now + botWanderTime*(0.5+rand.Float64())
			}
			input.MoveAngle, input.AimAngle = heading, heading
		}
		a.mu.RUnlock()

		bot.SetInput(input)
	}
}

// decide fights the nearest enemy in sight. With none in sight, it walks to a power-up nearby, or
// marches toward the nearest enemy anywhere, and reports that the bot should steer around obstacles
// on its way. The caller holds a lock.
func (a *Arena) decide(bot *Fighter) (Input, bool) {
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

	if nearest < botSight {
		input := Input{Fire: true, Special: crowd >= burstCrowd, AimAngle: aim, MoveAngle: aim, MovePower: 255}
		if nearest < botKeepAway {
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
		if !a.world.blocked(bot.x+math.Cos(candidate)*botLookAhead, bot.y+math.Sin(candidate)*botLookAhead, troopRadius) {
			return candidate
		}
	}

	return want + math.Pi
}
