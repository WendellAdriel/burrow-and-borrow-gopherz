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
)

// runBot is a bot's goroutine: after every step it picks a target, then walks and shoots. Bots use
// no specials or power-ups.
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
		input, wander := a.decide(bot, heading)
		if wander && (a.now >= turnAt || a.world.blocked(bot.x+math.Cos(heading)*botLookAhead, bot.y+math.Sin(heading)*botLookAhead, playerRadius)) {
			heading = a.freeHeading(bot, heading)
			turnAt = a.now + botWanderTime*(0.5+rand.Float64())
			input.MoveAngle = heading
		}
		a.mu.RUnlock()

		bot.SetInput(input)
	}
}

// decide aims at the nearest enemy in sight, or reports that the bot should wander. The caller
// holds a lock.
func (a *Arena) decide(bot *Fighter, heading float64) (Input, bool) {
	var target *Fighter
	nearest := botSight
	for _, p := range a.players {
		if !p.alive || factionOf(p.ID) == factionOf(bot.ID) {
			continue
		}
		if d := math.Hypot(p.x-bot.x, p.y-bot.y); d < nearest {
			target, nearest = p, d
		}
	}
	if target == nil {
		return Input{MoveAngle: heading, MovePower: 255, AimAngle: heading}, true
	}

	aim := math.Atan2(target.y-bot.y, target.x-bot.x)
	input := Input{Fire: true, AimAngle: aim, MoveAngle: aim, MovePower: 255}
	if nearest < botKeepAway {
		input.MoveAngle = aim + math.Pi/2
	}

	return input, false
}

// freeHeading turns the bot toward a direction with no obstacle just ahead.
func (a *Arena) freeHeading(bot *Fighter, heading float64) float64 {
	for range 8 {
		candidate := heading + (rand.Float64()-0.5)*math.Pi
		if !a.world.blocked(bot.x+math.Cos(candidate)*botLookAhead, bot.y+math.Sin(candidate)*botLookAhead, playerRadius) {
			return candidate
		}
		heading += math.Pi / 2
	}

	return heading
}
