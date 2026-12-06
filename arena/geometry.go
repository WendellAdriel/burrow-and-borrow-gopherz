package arena

import "math"

const (
	powerUpSpeed uint8 = 1
	powerUpRapid uint8 = 2
)

func powerUpKind(kind string) uint8 {
	if kind == "speed" {
		return powerUpSpeed
	}

	return powerUpRapid
}

// push moves a circle at (x, y) out of every obstacle and back inside the arena.
func (m *Map) push(x, y, radius float64) (float64, float64) {
	for _, o := range m.Obstacles {
		if o.Kind == "circle" {
			dx, dy := x-o.X, y-o.Y
			d := math.Hypot(dx, dy)
			if gap := o.R + radius; d < gap {
				if d == 0 {
					dx, d = 1, 1
				}
				x, y = o.X+dx/d*gap, o.Y+dy/d*gap
			}

			continue
		}

		cx, cy := min(max(x, o.X), o.X+o.W), min(max(y, o.Y), o.Y+o.H)
		dx, dy := x-cx, y-cy
		d := math.Hypot(dx, dy)
		if d >= radius {
			continue
		}
		if d > 0 {
			x, y = cx+dx/d*radius, cy+dy/d*radius

			continue
		}

		// The center is inside the rectangle: leave by the nearest side.
		left, right, top, bottom := x-o.X, o.X+o.W-x, y-o.Y, o.Y+o.H-y
		switch min(left, right, top, bottom) {
		case left:
			x = o.X - radius
		case right:
			x = o.X + o.W + radius
		case top:
			y = o.Y - radius
		default:
			y = o.Y + o.H + radius
		}
	}

	return min(max(x, radius), m.Width-radius), min(max(y, radius), m.Height-radius)
}

// trace returns the fraction of the segment from (x, y) along (dx, dy) where it first meets an
// obstacle or the arena's edge, or +Inf when the whole segment is clear.
func (m *Map) trace(x, y, dx, dy float64) float64 {
	stop := math.Inf(1)
	for _, o := range m.Obstacles {
		if o.Kind == "circle" {
			stop = min(stop, segmentCircle(x, y, dx, dy, o.X, o.Y, o.R))
		} else {
			stop = min(stop, segmentRect(x, y, dx, dy, o.X, o.Y, o.X+o.W, o.Y+o.H))
		}
	}
	if edge := segmentLeaves(x, y, dx, dy, m.Width, m.Height); edge <= 1 {
		stop = min(stop, edge)
	}

	return stop
}

// blocked reports whether a circle at (x, y) overlaps an obstacle or the arena's edge.
func (m *Map) blocked(x, y, radius float64) bool {
	px, py := m.push(x, y, radius)

	return px != x || py != y
}

// segmentCircle returns the fraction t in [0, 1] where the segment first touches the circle, or +Inf.
func segmentCircle(x, y, dx, dy, cx, cy, r float64) float64 {
	fx, fy := x-cx, y-cy
	if fx*fx+fy*fy <= r*r {
		return 0
	}
	a := dx*dx + dy*dy
	if a == 0 {
		return math.Inf(1)
	}
	b := 2 * (fx*dx + fy*dy)
	c := fx*fx + fy*fy - r*r
	disc := b*b - 4*a*c
	if disc < 0 {
		return math.Inf(1)
	}
	t := (-b - math.Sqrt(disc)) / (2 * a)
	if t < 0 || t > 1 {
		return math.Inf(1)
	}

	return t
}

// segmentRect returns the fraction t in [0, 1] where the segment first enters the rectangle, or +Inf.
func segmentRect(x, y, dx, dy, minX, minY, maxX, maxY float64) float64 {
	enter, exit := 0.0, 1.0
	for _, axis := range [2][4]float64{{x, dx, minX, maxX}, {y, dy, minY, maxY}} {
		from, delta, low, high := axis[0], axis[1], axis[2], axis[3]
		if delta == 0 {
			if from < low || from > high {
				return math.Inf(1)
			}

			continue
		}
		t1, t2 := (low-from)/delta, (high-from)/delta
		enter, exit = max(enter, min(t1, t2)), min(exit, max(t1, t2))
		if enter > exit {
			return math.Inf(1)
		}
	}

	return enter
}

// segmentLeaves returns the fraction t where the segment leaves the arena, or +Inf if it stays in.
func segmentLeaves(x, y, dx, dy, width, height float64) float64 {
	t := math.Inf(1)
	for _, axis := range [2][3]float64{{x, dx, width}, {y, dy, height}} {
		from, delta, size := axis[0], axis[1], axis[2]
		switch {
		case delta < 0:
			t = min(t, -from/delta)
		case delta > 0:
			t = min(t, (size-from)/delta)
		}
	}

	return t
}
