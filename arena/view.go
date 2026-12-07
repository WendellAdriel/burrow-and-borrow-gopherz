package arena

import (
	"cmp"
	"math"
	"slices"
)

// view builds the frame for the part of the map a viewer sees, plus viewMargin: troops and
// bullets nearest the view's center first, so the encoder's caps drop the edges. The caller
// holds a lock.
func (a *Arena) view(v View) Frame {
	w, h := min(max(v.W, 0), maxViewW), min(max(v.H, 0), maxViewH)
	cx, cy := v.X+v.W/2, v.Y+v.H/2
	left, right := cx-w/2-viewMargin, cx+w/2+viewMargin
	top, bottom := cy-h/2-viewMargin, cy+h/2+viewMargin
	inside := func(x, y float64) bool { return x >= left && x <= right && y >= top && y <= bottom }

	f := Frame{Tick: a.tick}
	if a.linked() {
		f.Flags |= FrameLinkUp
	}
	f.Ace, f.Veteran = a.heroes()

	for _, p := range a.troops {
		if p.alive && inside(p.x, p.y) {
			f.Troops = append(f.Troops, p.record(a.now))
		}
	}
	for _, mirror := range a.peer.troops {
		if mirror.HP > 0 && inside(mirror.X, mirror.Y) {
			f.Troops = append(f.Troops, mirror)
		}
	}
	slices.SortFunc(f.Troops, func(x, y Troop) int {
		return cmp.Compare(math.Hypot(x.X-cx, x.Y-cy), math.Hypot(y.X-cx, y.Y-cy))
	})

	for _, b := range a.bullets {
		if inside(b.x, b.y) {
			f.Bullets = append(f.Bullets, Bullet{X: b.x, Y: b.y, Angle: b.angle, Faction: b.faction})
		}
	}
	slices.SortFunc(f.Bullets, func(x, y Bullet) int {
		return cmp.Compare(math.Hypot(x.X-cx, x.Y-cy), math.Hypot(y.X-cx, y.Y-cy))
	})

	for _, spots := range [][]powerUp{a.powerUps, a.peer.powerUps} {
		for _, spot := range spots {
			if spot.waiting && inside(spot.x, spot.y) {
				f.PowerUps = append(f.PowerUps, PowerUp{ID: spot.id, Kind: spot.kind, X: spot.x, Y: spot.y})
			}
		}
	}

	return f
}

// dots lists every living troop on both sides for the minimap. The caller holds a lock.
func (a *Arena) dots() []Dot {
	dots := make([]Dot, 0, len(a.troops)+len(a.peer.troops))
	for _, p := range a.troops {
		if p.alive {
			dots = append(dots, Dot{X: p.x, Y: p.y})
		}
	}
	for _, mirror := range a.peer.troops {
		if mirror.HP > 0 {
			dots = append(dots, Dot{X: mirror.X, Y: mirror.Y, Faction: 1})
		}
	}

	return dots
}
