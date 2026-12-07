package arena

import "time"

// burstMemory is how long a Goroutine Burst bullet is remembered after it is fired: its flight of
// up to 1 s plus the round trip before the peer's kill comes back.
const burstMemory = 3.0

// battle is what Gopherz counts in the running battle. The arena's lock guards it.
type battle struct {
	// id is the battle's start in Unix seconds, always on the hour.
	id          int64
	totals      Totals
	lifespanSum float64
	ace         *Ace
	classAces   PerClass[*Ace]
	veteran     *Veteran
	// based counts the base troops fielded, which picks each one's class from baseRotation.
	based int
	// dropped is the latest airdrop landed, -1 before the first.
	dropped int
	// tallies are the kills of every troop fielded in this battle, kept after it dies, since its
	// last bullets can still kill. A shooter missing here fought in an earlier battle.
	tallies map[uint32]*tally
	// bursts are the Goroutine Burst bullets still in flight or awaiting the peer's report, until
	// the world time each maps to.
	bursts map[uint32]float64

	runtime         Runtime
	cpuSum, stepSum float64
	samples         int
	rttSum          float64
	rttSamples      int

	// leader is the faction ahead on kills the last time one was, "" until one is.
	leader Faction
	lead   LeadCount

	// timeline is one point a minute, the latest last.
	timeline []Point

	// aceID and veteranID mark the heroes in frames, from the latest measure of both sides.
	aceID, veteranID uint32
}

type tally struct {
	tag   string
	class uint8
	kills int
}

func newBattle(id int64) battle {
	return battle{id: id, dropped: -1, tallies: map[uint32]*tally{}, bursts: map[uint32]float64{}}
}

func (b *battle) fielded(p *Fighter) {
	b.tallies[p.ID] = &tally{tag: p.Tag(), class: p.Class}
	b.totals.Fielded++
	b.totals.Classes.at(p.Class).Fielded++
	if p.Reinforcement {
		b.totals.Reinforcements++
	}
}

// seconds is how long the battle has run by the wall clock, so both servers agree on it.
func (a *Arena) seconds() float64 {
	return a.config.Now().Sub(time.Unix(a.battle.id, 0)).Seconds()
}

// died counts one of our troops killed by a Crustacean: a death for us, a kill for them.
func (a *Arena) died(p *Fighter) {
	b := &a.battle
	b.totals.Deaths++
	b.totals.Classes.at(p.Class).Deaths++
	b.lifespanSum += a.now - p.bornAt
	b.totals.AverageLifespanSeconds = b.lifespanSum / float64(b.totals.Deaths)
	a.checkVeteran(p)
	b.countLead(b.totals.Kills, b.totals.Deaths)
}

// scored counts a kill by one of our troops, as the peer reported it. Kills by troops of an earlier
// battle are ignored.
func (a *Arena) scored(shooter, bulletID uint32) {
	b := &a.battle
	t, ok := b.tallies[shooter]
	if !ok {
		return
	}
	b.totals.Kills++
	if _, burst := b.bursts[bulletID]; burst {
		b.totals.SpecialEffect++
	}
	t.kills++
	b.totals.Classes.at(t.class).Kills++
	ace := &Ace{ID: shooter, Tag: t.tag, Faction: FactionGopherz, Class: classOf(t.class).Name, Kills: t.kills, At: a.seconds()}
	if b.ace == nil || t.kills > b.ace.Kills {
		b.ace = ace
	}
	if best := b.classAces.at(t.class); *best == nil || t.kills > (*best).Kills {
		*best = ace
	}
	b.countLead(b.totals.Kills, b.totals.Deaths)
}

// checkVeteran makes p the Veteran when it has stayed alive the longest so far.
func (a *Arena) checkVeteran(p *Fighter) {
	life := a.now - p.bornAt
	if a.battle.veteran == nil || life > a.battle.veteran.Seconds {
		a.battle.veteran = &Veteran{ID: p.ID, Tag: p.Tag(), Faction: FactionGopherz, Seconds: life}
	}
}

// countLead follows who is ahead on kills. Every Gopher death is a Crustacean kill, so Gopherz
// counts the lead for both sides. Being level is no lead, so ahead, level, then ahead again for the
// same side is no change.
func (b *battle) countLead(gopherz, crustaceanz int) {
	leader, gap := FactionGopherz, gopherz-crustaceanz
	if gap < 0 {
		leader, gap = FactionCrustaceanz, -gap
	}
	if gap == 0 {
		return
	}
	if b.leader != "" && b.leader != leader {
		b.lead.Changes++
	}
	b.leader = leader
	if b.lead.Biggest == nil || gap > b.lead.Biggest.Kills {
		b.lead.Biggest = &Lead{Faction: leader, Kills: gap}
	}
}

// sample adds one meter reading to the battle's runtime peaks and averages.
func (b *battle) sample(m Meter) {
	r := &b.runtime
	r.Runtime = m.Runtime
	r.PeakRSSBytes = max(r.PeakRSSBytes, m.RSSBytes)
	r.PeakCPUPercent = max(r.PeakCPUPercent, m.CPUPercent)
	r.PeakStepMicros = max(r.PeakStepMicros, m.StepMicros)
	r.PeakTasks = max(r.PeakTasks, m.Tasks)
	r.PeakTroops = max(r.PeakTroops, m.Troops)
	b.samples++
	b.cpuSum += m.CPUPercent
	b.stepSum += m.StepMicros
	r.AverageCPUPercent = b.cpuSum / float64(b.samples)
	r.AverageStepMicros = b.stepSum / float64(b.samples)
}

// startedAt and endsAt are the battle's hour as RFC 3339 times.
func (b *battle) startedAtText() string {
	return time.Unix(b.id, 0).UTC().Format(time.RFC3339)
}

func (b *battle) endsAtText() string {
	return time.Unix(b.id, 0).UTC().Add(time.Hour).Format(time.RFC3339)
}
