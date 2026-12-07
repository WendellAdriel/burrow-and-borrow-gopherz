package arena

// grid sorts the living Gophers into the map's grid squares once per step, so each enemy bullet
// only checks the troops around it. The caller holds the write lock.
func (a *Arena) grid() [][]*Fighter {
	if len(a.targets) != len(a.world.cells) {
		a.targets = make([][]*Fighter, len(a.world.cells))
	}
	for i := range a.targets {
		a.targets[i] = a.targets[i][:0]
	}
	for _, p := range a.troops {
		if p.alive {
			a.world.eachCell(p.x, p.y, p.x, p.y, func(cell int) { a.targets[cell] = append(a.targets[cell], p) })
		}
	}

	return a.targets
}

// target finds the first Gopher the bullet's path touches before stop. Only Crustacean bullets hit
// here: the Crustaceanz server decides hits on its own troops. Protected Gophers let bullets pass.
func (a *Arena) target(targets [][]*Fighter, b bullet, dx, dy, stop float64) *Fighter {
	if b.faction == factionOf(0) {
		return nil
	}

	var victim *Fighter
	stop = min(stop, 1)
	left, right := min(b.x, b.x+dx)-maxRadius, max(b.x, b.x+dx)+maxRadius
	top, bottom := min(b.y, b.y+dy)-maxRadius, max(b.y, b.y+dy)+maxRadius
	a.world.eachCell(left, top, right, bottom, func(cell int) {
		for _, p := range targets[cell] {
			if !p.alive || active(a.now, p.protectedUntil) {
				continue
			}
			if t := segmentCircle(b.x, b.y, dx, dy, p.x, p.y, classOf(p.Class).Radius); t <= stop {
				victim, stop = p, t
			}
		}
	})

	return victim
}
