package arena

import "math"

const (
	powerUpSpeed      uint8 = 1
	powerUpRapid      uint8 = 2
	powerUpMedkit     uint8 = 3
	powerUpDamage     uint8 = 4
	powerUpRicochet   uint8 = 5
	powerUpOvershield uint8 = 6
	powerUpRally      uint8 = 7
)

// powerUpNames are the kinds' names in protocol/maps and JSON, by their wire number.
var powerUpNames = [...]string{
	powerUpSpeed: "speed", powerUpRapid: "rapid", powerUpMedkit: "medkit", powerUpDamage: "damage",
	powerUpRicochet: "ricochet", powerUpOvershield: "overshield", powerUpRally: "rally",
}

// powerUpKinds numbers the kinds in protocol/maps the way the wire does.
var powerUpKinds = func() map[string]uint8 {
	kinds := make(map[string]uint8, len(powerUpNames))
	for kind, name := range powerUpNames {
		if name != "" {
			kinds[name] = uint8(kind)
		}
	}

	return kinds
}()

// gridCell is the side of the squares that index obstacles, so a troop or a bullet only checks the
// obstacles around it.
const gridCell = 256.0

// index lists, for every grid square, the obstacles that overlap it.
func (m *Map) index() {
	m.cols = int(math.Ceil(m.Width / gridCell))
	m.cells = make([][]int, m.cols*int(math.Ceil(m.Height/gridCell)))
	for i, o := range m.Obstacles {
		left, top, right, bottom := o.X, o.Y, o.X+o.W, o.Y+o.H
		if o.Kind == "circle" {
			left, top, right, bottom = o.X-o.R, o.Y-o.R, o.X+o.R, o.Y+o.R
		}
		m.eachCell(left, top, right, bottom, func(cell int) { m.cells[cell] = append(m.cells[cell], i) })
	}
}

// eachCell calls visit for every grid square the box touches, clamped to the map.
func (m *Map) eachCell(left, top, right, bottom float64, visit func(cell int)) {
	rows := len(m.cells) / m.cols
	clamp := func(v float64, n int) int { return min(max(int(v/gridCell), 0), n-1) }
	for row := clamp(top, rows); row <= clamp(bottom, rows); row++ {
		for col := clamp(left, m.cols); col <= clamp(right, m.cols); col++ {
			visit(row*m.cols + col)
		}
	}
}

// near calls visit for the obstacles around the box. An obstacle in several squares comes up once
// per square, which push and trace both tolerate.
func (m *Map) near(left, top, right, bottom float64, visit func(o *Obstacle)) {
	m.eachCell(left, top, right, bottom, func(cell int) {
		for _, i := range m.cells[cell] {
			visit(&m.Obstacles[i])
		}
	})
}

// push moves a circle at (x, y) out of every obstacle and back inside the arena.
func (m *Map) push(x, y, radius float64) (float64, float64) {
	m.near(x-radius, y-radius, x+radius, y+radius, func(o *Obstacle) {
		if o.Kind == "circle" {
			dx, dy := x-o.X, y-o.Y
			d := math.Hypot(dx, dy)
			if gap := o.R + radius; d < gap {
				if d == 0 {
					dx, d = 1, 1
				}
				x, y = o.X+dx/d*gap, o.Y+dy/d*gap
			}

			return
		}

		cx, cy := min(max(x, o.X), o.X+o.W), min(max(y, o.Y), o.Y+o.H)
		dx, dy := x-cx, y-cy
		d := math.Hypot(dx, dy)
		if d >= radius {
			return
		}
		if d > 0 {
			x, y = cx+dx/d*radius, cy+dy/d*radius

			return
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
	})

	return min(max(x, radius), m.Width-radius), min(max(y, radius), m.Height-radius)
}

// trace returns the fraction of the segment from (x, y) along (dx, dy) where it first meets an
// obstacle or the arena's edge, or +Inf when the whole segment is clear, with the unit normal of
// the surface it meets there.
func (m *Map) trace(x, y, dx, dy float64) (stop, nx, ny float64) {
	stop = math.Inf(1)
	meet := func(t, normalX, normalY float64) {
		if t < stop {
			stop, nx, ny = t, normalX, normalY
		}
	}
	m.near(min(x, x+dx), min(y, y+dy), max(x, x+dx), max(y, y+dy), func(o *Obstacle) {
		if o.Kind == "circle" {
			t := segmentCircle(x, y, dx, dy, o.X, o.Y, o.R)
			meet(t, (x+dx*t-o.X)/o.R, (y+dy*t-o.Y)/o.R)
		} else {
			meet(segmentRect(x, y, dx, dy, o.X, o.Y, o.X+o.W, o.Y+o.H))
		}
	})
	if edge, normalX, normalY := segmentLeaves(x, y, dx, dy, m.Width, m.Height); edge <= 1 {
		meet(edge, normalX, normalY)
	}

	return stop, nx, ny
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

// segmentRect returns the fraction t in [0, 1] where the segment first enters the rectangle, or
// +Inf, with the normal of the side it enters by.
func segmentRect(x, y, dx, dy, minX, minY, maxX, maxY float64) (t, nx, ny float64) {
	enter, exit := 0.0, 1.0
	for i, axis := range [2][4]float64{{x, dx, minX, maxX}, {y, dy, minY, maxY}} {
		from, delta, low, high := axis[0], axis[1], axis[2], axis[3]
		if delta == 0 {
			if from < low || from > high {
				return math.Inf(1), 0, 0
			}

			continue
		}
		t1, t2 := (low-from)/delta, (high-from)/delta
		if near := min(t1, t2); near > enter {
			enter, nx, ny = near, 0, 0
			if i == 0 {
				nx = -math.Copysign(1, delta)
			} else {
				ny = -math.Copysign(1, delta)
			}
		}
		exit = min(exit, max(t1, t2))
		if enter > exit {
			return math.Inf(1), 0, 0
		}
	}

	return enter, nx, ny
}

// segmentLeaves returns the fraction t where the segment leaves the arena, or +Inf if it stays in,
// with the inward normal of the edge it crosses.
func segmentLeaves(x, y, dx, dy, width, height float64) (t, nx, ny float64) {
	t = math.Inf(1)
	for i, axis := range [2][3]float64{{x, dx, width}, {y, dy, height}} {
		from, delta, size := axis[0], axis[1], axis[2]
		at := math.Inf(1)
		switch {
		case delta < 0:
			at = -from / delta
		case delta > 0:
			at = (size - from) / delta
		}
		if at < t {
			t, nx, ny = at, 0, 0
			if i == 0 {
				nx = -math.Copysign(1, delta)
			} else {
				ny = -math.Copysign(1, delta)
			}
		}
	}

	return t, nx, ny
}
