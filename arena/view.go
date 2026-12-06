package arena

import (
	"cmp"
	"math"
	"slices"
)

// view builds what p sees this tick: p first, then everyone else and every bullet nearest first.
// The caller holds a lock.
func (a *Arena) view(p *Fighter) Frame {
	f := Frame{
		Tick:    a.tick,
		Special: tenths(a.now, p.specialReadyAt),
		Score:   p.score,
		Players: make([]Player, 0, len(a.players)),
		Bullets: make([]Bullet, 0, len(a.bullets)),
	}
	if !p.alive {
		f.Respawn = max(tenths(a.now, p.respawnAt), 1)
	}

	if a.linked() {
		f.Flags |= FrameLinkUp
	}
	f.Players = append(f.Players, p.record(a.now))
	for _, other := range a.players {
		if other != p && other.alive {
			f.Players = append(f.Players, other.record(a.now))
		}
	}
	for _, mirror := range a.peer.players {
		if mirror.HP > 0 {
			f.Players = append(f.Players, mirror)
		}
	}
	others := f.Players[1:]
	slices.SortFunc(others, func(x, y Player) int {
		return cmp.Compare(math.Hypot(x.X-p.x, x.Y-p.y), math.Hypot(y.X-p.x, y.Y-p.y))
	})

	for _, b := range a.bullets {
		f.Bullets = append(f.Bullets, Bullet{X: b.x, Y: b.y, Angle: b.angle, Faction: b.faction})
	}
	slices.SortFunc(f.Bullets, func(x, y Bullet) int {
		return cmp.Compare(math.Hypot(x.X-p.x, x.Y-p.y), math.Hypot(y.X-p.x, y.Y-p.y))
	})

	for _, spots := range [][]powerUp{a.powerUps, a.peer.powerUps} {
		for _, spot := range spots {
			if spot.waiting {
				f.PowerUps = append(f.PowerUps, PowerUp{ID: spot.id, Kind: spot.kind, X: spot.x, Y: spot.y})
			}
		}
	}

	return f
}

// tenths counts the tenths of a second from now until deadline, 0 once it has passed.
func tenths(now, deadline float64) uint8 {
	if !active(now, deadline) {
		return 0
	}

	return uint8(min(math.Ceil((deadline-now-timeSlack)*10), math.MaxUint8))
}
