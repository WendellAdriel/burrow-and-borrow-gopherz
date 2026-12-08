package arena

import (
	"maps"
	"slices"
	"time"
)

// finalWait is how long a finished battle waits for Crustaceanz's final stats before it is saved
// with the totals last heard, marked partial.
const finalWait = 5 * time.Second

// Point is one minute of a battle's timeline.
type Point struct {
	Minute   int                `json:"minute"`
	Kills    map[Faction]int    `json:"kills"`
	Alive    map[Faction]int    `json:"alive"`
	RSSBytes map[Faction]uint64 `json:"rssBytes"`
}

// Record is a battle as it is saved: every minute while it runs, and once when it ends.
type Record struct {
	Stats    Battle
	Timeline []Point
	// PeerProcess is the Crustaceanz process whose totals Stats holds, so a resumed battle can tell
	// whether Crustaceanz restarted too.
	PeerProcess string
	// PeerReports are the latest stats of each Crustaceanz process on the battle, each with only
	// its own totals, so a resumed battle adds them up again. Stats holds their sum.
	PeerReports map[string]LinkStats
	Finished    bool
	// Partial is set when Crustaceanz's final stats never came, so its totals are the last heard.
	Partial bool
}

// Winner is the faction with more kills, or "draw".
func (r Record) Winner() string {
	gopherz, crustaceanz := r.Stats.Factions[FactionGopherz].Kills, r.Stats.Factions[FactionCrustaceanz].Kills
	switch {
	case gopherz > crustaceanz:
		return string(FactionGopherz)
	case crustaceanz > gopherz:
		return string(FactionCrustaceanz)
	default:
		return "draw"
	}
}

// ending is a battle that ended and waits for Crustaceanz's final stats.
type ending struct {
	id       int64
	ours     Battle
	timeline []Point
	reports  reports
	linked   bool
	heard    bool
	deadline time.Time
}

// reports are Crustaceanz's latest stats on one battle from each of its processes, so a restart of
// Crustaceanz, or of Gopherz resuming a checkpoint, never loses or doubles its totals.
type reports struct {
	byProcess map[string]LinkStats
	latest    string
}

// hear keeps a process's latest stats.
func (r *reports) hear(s LinkStats) {
	if r.byProcess == nil {
		r.byProcess = map[string]LinkStats{}
	}
	r.byProcess[s.Process], r.latest = s, s.Process
}

// restore adds a process's saved stats, unless it has already reported since.
func (r *reports) restore(s LinkStats) {
	if _, ok := r.byProcess[s.Process]; ok {
		return
	}
	if r.byProcess == nil {
		r.byProcess = map[string]LinkStats{}
	}
	r.byProcess[s.Process] = s
	if r.latest == "" {
		r.latest = s.Process
	}
}

// restoreAll adds each process's saved stats, unless it has already reported since, and makes
// latest the latest process when none has reported yet.
func (r *reports) restoreAll(saved map[string]LinkStats, latest string) {
	known := r.latest != ""
	for _, s := range saved {
		r.restore(s)
	}
	if !known {
		r.latest = latest
	}
}

// sum is the latest stats with the totals of every other process added, or nil before any.
func (r *reports) sum() *LinkStats {
	s, ok := r.byProcess[r.latest]
	if !ok {
		return nil
	}
	for process, other := range r.byProcess {
		if process == r.latest {
			continue
		}
		s.Totals = addTotals(other.Totals, s.Totals)
		s.Runtime = addRuntime(other.Runtime, s.Runtime)
		s.Ace = betterAce(other.Ace, s.Ace)
		s.ClassAces = betterAces(other.ClassAces, s.ClassAces)
		s.Veteran = betterVeteran(other.Veteran, s.Veteran)
	}

	return &s
}

// checkpoint adds a timeline point at each new minute of the battle and keeps the battle to save.
// The caller holds the write lock.
func (a *Arena) checkpoint(b Battle) {
	minute := int(a.seconds() / 60)
	timeline := a.battle.timeline
	if len(timeline) > 0 && timeline[len(timeline)-1].Minute >= minute {
		return
	}
	a.battle.timeline = append(timeline, point(b, minute))
	r := Record{Stats: b, Timeline: slices.Clone(a.battle.timeline), PeerProcess: a.peer.reports.latest, PeerReports: maps.Clone(a.peer.reports.byProcess)}
	a.saved = &r
}

// heard keeps the peer's latest stats on the running battle. The caller holds the write lock.
func (a *Arena) heard(stats LinkStats) {
	a.peer.reports.hear(stats)
}

// theirs is Crustaceanz's battle so far, across its processes. The caller holds a lock.
func (a *Arena) theirs() *LinkStats {
	return a.peer.reports.sum()
}

// endingFor is the ended battle with the ID, or nil. The caller holds a lock.
func (a *Arena) endingFor(id int64) *ending {
	for _, e := range a.endings {
		if e.id == id {
			return e
		}
	}

	return nil
}

// BattleID is the running battle: its hour in Unix seconds.
func (a *Arena) BattleID() int64 {
	a.mu.RLock()
	defer a.mu.RUnlock()

	return a.battle.id
}

// TakeRecords returns the battle records to save since the last call: the running battle at each
// new minute, and each ended battle once Crustaceanz's final stats came or finalWait passed.
func (a *Arena) TakeRecords() []Record {
	a.mu.Lock()
	defer a.mu.Unlock()

	var records []Record
	if a.saved != nil {
		records = append(records, *a.saved)
		a.saved = nil
	}
	now := a.config.Now()
	a.endings = slices.DeleteFunc(a.endings, func(e *ending) bool {
		if !e.heard && now.Before(e.deadline) {
			return false
		}
		stats := withPeer(e.ours, e.reports.sum(), e.linked)
		records = append(records, Record{
			Stats: stats, Timeline: append(e.timeline, point(stats, 60)), PeerProcess: e.reports.latest,
			PeerReports: maps.Clone(e.reports.byProcess), Finished: true, Partial: !e.heard,
		})

		return true
	})

	return records
}

// Resume adds a saved checkpoint to its battle after a restart of this server: the running one, or
// one that ended since the restart. It reports whether the arena had that battle.
func (a *Arena) Resume(r Record) bool {
	a.mu.Lock()
	defer a.mu.Unlock()

	if r.Stats.ID == a.battle.id {
		a.resumeRunning(r)

		return true
	}
	e := a.endingFor(r.Stats.ID)
	if e == nil {
		return false
	}
	e.ours = resumeOurs(r.Stats, e.ours)
	e.timeline = mergeTimeline(r.Timeline, e.timeline)
	restorePeer(&e.reports, r)

	return true
}

// resumeRunning adds a checkpoint to the running battle. The caller holds the write lock.
func (a *Arena) resumeRunning(r Record) {
	// A checkpoint taken before the resume misses the saved totals and must not overwrite them.
	a.saved = nil
	b := &a.battle

	saved := r.Stats.Factions[FactionGopherz]
	b.lifespanSum += saved.AverageLifespanSeconds * float64(saved.Deaths)
	b.totals = addTotals(saved, b.totals)
	// Troop IDs restart with this server, so a saved hero keeps its tag but no longer marks a troop.
	if saved := r.Stats.Ace; saved != nil && saved.Faction == FactionGopherz {
		ace := *saved
		ace.ID = 0
		b.ace = betterAce(&ace, b.ace)
	}
	// The saved overall Ace may be a Crustacean, so our best class Ace stands in as our own Ace.
	for c := range uint8(len(classes)) {
		if saved := *r.Stats.ClassAces.at(c); saved != nil && saved.Faction == FactionGopherz {
			ace := *saved
			ace.ID = 0
			*b.classAces.at(c) = betterAce(&ace, *b.classAces.at(c))
			b.ace = betterAce(b.ace, &ace)
		}
	}
	if saved := r.Stats.Veteran; saved != nil && saved.Faction == FactionGopherz {
		veteran := *saved
		veteran.ID = 0
		b.veteran = betterVeteran(&veteran, b.veteran)
	}
	b.lead.Changes += r.Stats.LeadChanges
	if r.Stats.BiggestLead != nil && (b.lead.Biggest == nil || r.Stats.BiggestLead.Kills > b.lead.Biggest.Kills) {
		b.lead.Biggest = r.Stats.BiggestLead
	}
	switch {
	case b.totals.Kills > b.totals.Deaths:
		b.leader = FactionGopherz
	case b.totals.Deaths > b.totals.Kills:
		b.leader = FactionCrustaceanz
	}
	b.runtime = addRuntime(r.Stats.Runtime[FactionGopherz], b.runtime)
	b.timeline = mergeTimeline(r.Timeline, b.timeline)
	restorePeer(&a.peer.reports, r)
}

// resumeOurs adds a checkpoint's Gopherz side to an ended battle's.
func resumeOurs(saved, later Battle) Battle {
	b := later
	b.Factions = map[Faction]Totals{
		FactionGopherz:     addTotals(saved.Factions[FactionGopherz], later.Factions[FactionGopherz]),
		FactionCrustaceanz: later.Factions[FactionCrustaceanz],
	}
	b.Runtime = map[Faction]Runtime{FactionGopherz: addRuntime(saved.Runtime[FactionGopherz], later.Runtime[FactionGopherz])}
	if saved.Ace != nil && saved.Ace.Faction == FactionGopherz {
		b.Ace = betterAce(saved.Ace, b.Ace)
	}
	for c := range uint8(len(classes)) {
		if ace := *saved.ClassAces.at(c); ace != nil && ace.Faction == FactionGopherz {
			*b.ClassAces.at(c) = betterAce(ace, *b.ClassAces.at(c))
		}
	}
	if saved.Veteran != nil && saved.Veteran.Faction == FactionGopherz {
		b.Veteran = betterVeteran(saved.Veteran, b.Veteran)
	}
	b.LeadChanges += saved.LeadChanges
	if saved.BiggestLead != nil && (b.BiggestLead == nil || saved.BiggestLead.Kills > b.BiggestLead.Kills) {
		b.BiggestLead = saved.BiggestLead
	}

	return b
}

// mergeTimeline keeps the saved points and only the later points past them: points taken since the
// restart and before the resume hold only part of the battle.
func mergeTimeline(saved, later []Point) []Point {
	merged := slices.Clone(saved)
	for _, p := range later {
		if len(merged) == 0 || p.Minute > merged[len(merged)-1].Minute {
			merged = append(merged, p)
		}
	}

	return merged
}

// savedPeer is the Crustaceanz side of a checkpoint as the stats of the process that sent it.
// restorePeer adds a checkpoint's Crustaceanz stats to the battle's reports: each process's own
// when it has them, or else their sum as its latest process's, as checkpoints before them saved.
func restorePeer(into *reports, r Record) {
	if len(r.PeerReports) > 0 {
		into.restoreAll(r.PeerReports, r.PeerProcess)

		return
	}
	if theirs, ok := savedPeer(r); ok {
		into.restore(theirs)
	}
}

func savedPeer(r Record) (LinkStats, bool) {
	theirs := LinkStats{
		Type: "stats", Battle: r.Stats.ID, Process: r.PeerProcess,
		Totals: r.Stats.Factions[FactionCrustaceanz], Runtime: r.Stats.Runtime[FactionCrustaceanz],
	}
	if r.Stats.Ace != nil && r.Stats.Ace.Faction == FactionCrustaceanz {
		theirs.Ace = r.Stats.Ace
	}
	if r.Stats.Veteran != nil && r.Stats.Veteran.Faction == FactionCrustaceanz {
		theirs.Veteran = r.Stats.Veteran
	}
	for c := range uint8(len(classes)) {
		if ace := *r.Stats.ClassAces.at(c); ace != nil && ace.Faction == FactionCrustaceanz {
			*theirs.ClassAces.at(c) = ace
		}
	}

	return theirs, r.PeerProcess != "" && theirs.Totals != (Totals{})
}

// addTotals adds an earlier part of a battle to a later one. Alive is the later part's.
func addTotals(earlier, later Totals) Totals {
	t := Totals{
		Alive:          later.Alive,
		PeakAlive:      max(earlier.PeakAlive, later.PeakAlive),
		Fielded:        earlier.Fielded + later.Fielded,
		Reinforcements: earlier.Reinforcements + later.Reinforcements,
		Kills:          earlier.Kills + later.Kills,
		Deaths:         earlier.Deaths + later.Deaths,
		Shots:          earlier.Shots + later.Shots,
		Hits:           earlier.Hits + later.Hits,
		Specials:       earlier.Specials + later.Specials,
		SpecialEffect:  earlier.SpecialEffect + later.SpecialEffect,
		PowerUps:       earlier.PowerUps + later.PowerUps,
		Classes:        addClassTotals(earlier.Classes, later.Classes),
	}
	if t.Deaths > 0 {
		lived := earlier.AverageLifespanSeconds*float64(earlier.Deaths) + later.AverageLifespanSeconds*float64(later.Deaths)
		t.AverageLifespanSeconds = lived / float64(t.Deaths)
	}

	return t
}

// addRuntime keeps the peaks of both parts and the later part's averages.
func addRuntime(earlier, later Runtime) Runtime {
	r := later
	if r.Runtime == "" {
		r.Runtime = earlier.Runtime
	}
	r.PeakRSSBytes = max(earlier.PeakRSSBytes, later.PeakRSSBytes)
	r.PeakCPUPercent = max(earlier.PeakCPUPercent, later.PeakCPUPercent)
	r.PeakStepMicros = max(earlier.PeakStepMicros, later.PeakStepMicros)
	r.PeakTasks = max(earlier.PeakTasks, later.PeakTasks)
	r.PeakTroops = max(earlier.PeakTroops, later.PeakTroops)

	return r
}

// point is the battle's numbers at a minute of its timeline.
func point(b Battle, minute int) Point {
	p := Point{Minute: minute, Kills: map[Faction]int{}, Alive: map[Faction]int{}, RSSBytes: map[Faction]uint64{}}
	for _, f := range []Faction{FactionGopherz, FactionCrustaceanz} {
		p.Kills[f], p.Alive[f], p.RSSBytes[f] = b.Factions[f].Kills, b.Factions[f].Alive, b.Meters[f].RSSBytes
	}

	return p
}
