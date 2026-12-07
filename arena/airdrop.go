package arena

const (
	// airdropGopherz and airdropCrustaceanz are the crates' power-up IDs: drop n lands as
	// airdropGopherz + n mod 2, so the sides take turns owning it.
	airdropGopherz     uint8 = 254
	airdropCrustaceanz uint8 = 255
	// airdropEvery is the time between drops, from the start of the battle.
	airdropEvery = 600.0
)

// airdropKinds are the power-ups the drops hold, in turn.
var airdropKinds = [...]uint8{powerUpRicochet, powerUpOvershield, powerUpDamage}

// airdrop lands the drop due by the wall clock, if it hasn't landed yet. The crate of the drop
// before goes away. Gopherz spawns the crate when the drop is its own, and shows Crustaceanz's
// when its spawn already came. The caller holds the write lock.
func (a *Arena) airdrop() {
	due := min(int(a.seconds()/airdropEvery), len(a.world.Airdrops)-1)
	if due <= a.battle.dropped {
		return
	}
	a.battle.dropped = due
	landing, gone := airdropGopherz, airdropCrustaceanz
	if due%2 == 1 {
		landing, gone = gone, landing
	}
	a.crate(gone).waiting = false
	crate := a.crate(landing)
	a.placeCrate(crate, due)
	switch {
	case crate.id == airdropGopherz:
		crate.waiting = true
		a.emit(Event{Type: EventSpawn, PowerUpID: crate.id})
	case a.peer.pendingCrate:
		crate.waiting, a.peer.pendingCrate = true, false
	}
}

// crateSpawned shows Crustaceanz's crate where this server's clock landed it. A spawn that comes
// before its drop lands here waits for it, so the two clocks may differ a little. The caller holds
// the write lock.
func (a *Arena) crateSpawned() {
	if a.battle.dropped >= 0 && a.battle.dropped%2 == 1 {
		a.crate(airdropCrustaceanz).waiting = true

		return
	}
	a.peer.pendingCrate = true
}

// placeCrate moves a crate to drop n's spot with drop n's power-up.
func (a *Arena) placeCrate(crate *powerUp, n int) {
	spot := a.world.Airdrops[n]
	crate.x, crate.y, crate.kind = spot.X, spot.Y, airdropKinds[n%len(airdropKinds)]
}

// crate is the airdrop crate with the ID, ours or the peer's.
func (a *Arena) crate(id uint8) *powerUp {
	if id == airdropGopherz {
		return &a.powerUps[len(a.powerUps)-1]
	}

	return &a.peer.powerUps[len(a.peer.powerUps)-1]
}
