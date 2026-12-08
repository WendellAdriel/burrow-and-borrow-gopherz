package arena

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/coder/websocket"
)

const (
	// minCPUWindow is the shortest window a CPU reading covers. Over a few milliseconds, a burst of
	// work elsewhere in the process reads as several CPUs' worth.
	minCPUWindow = 100 * time.Millisecond
)

// meter counts the arena's work between measurements.
type meter struct {
	steps     atomic.Uint64
	stepNanos atomic.Int64
	bytes     atomic.Int64

	measuredAt time.Time
	cpuTime    time.Duration

	latest  atomic.Pointer[Meter]
	battle  atomic.Pointer[Battle]
	summary atomic.Pointer[[]outgoing]
}

func (m *meter) step(took time.Duration) {
	m.steps.Add(1)
	m.stepNanos.Add(took.Nanoseconds())
}

// Measure refreshes the meter, tells the peer our totals, and builds the battle so far for viewers
// and GET /stats. A tick runs it once a second.
func (a *Arena) Measure() error {
	now := time.Now()
	window := now.Sub(a.meter.measuredAt)
	elapsed := max(window.Seconds(), time.Millisecond.Seconds())
	cpuTime := processCPUTime()
	steps, stepNanos := a.meter.steps.Swap(0), a.meter.stepNanos.Swap(0)

	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)

	m := Meter{
		Runtime:        runtime.Version(),
		RSSBytes:       residentBytes(memory.Sys),
		Tasks:          runtime.NumGoroutine(),
		BytesPerSecond: uint64(max(float64(a.meter.bytes.Swap(0))/elapsed, 0)),
	}
	if window >= minCPUWindow {
		m.CPUPercent = 100 * (cpuTime - a.meter.cpuTime).Seconds() / window.Seconds()
	}
	if steps > 0 {
		m.StepMicros = float64(stepNanos) / float64(steps) / 1000
	}

	a.mu.Lock()
	m.Troops, m.Viewers = a.alive(), len(a.viewers)
	a.battle.sample(m)
	if a.linked() && a.peer.rttMillis > 0 {
		a.battle.rttSum += a.peer.rttMillis
		a.battle.rttSamples++
	}
	for _, p := range a.troops {
		if p.alive {
			a.checkVeteran(p)
		}
	}
	a.meter.latest.Store(&m)
	if a.linked() {
		a.peer.session.send(websocket.MessageText, mustJSON(a.linkStats(false)))
	}
	b := a.merged()
	a.battle.aceID, a.battle.veteranID = heroIDs(b)
	a.checkpoint(b)
	minimap := AppendMinimap(nil, a.dots())
	a.mu.Unlock()

	message, err := json.Marshal(BattleMessage{Type: "battle", Battle: b})
	if err != nil {
		return fmt.Errorf("arena: encode battle: %w", err)
	}

	a.meter.measuredAt, a.meter.cpuTime = now, cpuTime
	a.meter.battle.Store(&b)
	a.meter.summary.Store(&[]outgoing{{websocket.MessageBinary, minimap}, {websocket.MessageText, message}})

	return nil
}

// Meter returns the latest measurement.
func (a *Arena) Meter() Meter {
	if m := a.meter.latest.Load(); m != nil {
		return *m
	}

	return Meter{}
}

// summary is the minimap and the battle message viewers get once a second.
func (a *Arena) summary() []outgoing {
	if messages := a.meter.summary.Load(); messages != nil {
		return *messages
	}

	return nil
}

// Stats returns the latest battle so far, for GET /stats.
func (a *Arena) Stats() Battle {
	if b := a.meter.battle.Load(); b != nil {
		return *b
	}

	a.mu.RLock()
	defer a.mu.RUnlock()

	return a.merged()
}

// linkStats is our faction's battle so far, for the peer. The caller holds the write lock.
func (a *Arena) linkStats(final bool) LinkStats {
	totals := a.battle.totals
	totals.Alive = a.alive()
	lead := a.battle.lead

	return LinkStats{
		Type: "stats", Battle: a.battle.id, Process: a.process, Final: final,
		Totals: totals, Ace: a.battle.ace, ClassAces: a.battle.classAces, Veteran: a.battle.veteran,
		Viewers: len(a.viewers), Meter: a.Meter(), Runtime: a.battle.runtime, Lead: &lead,
	}
}

// merged is the battle so far on both sides. The caller holds a lock.
func (a *Arena) merged() Battle {
	return withPeer(a.ours(), a.theirs(), a.linked())
}

// ours is the battle so far as Gopherz counts it, with no Crustaceanz totals. The caller holds a lock.
func (a *Arena) ours() Battle {
	ours := a.battle.totals
	ours.Alive = a.alive()
	b := Battle{
		ID: a.battle.id, Arena: a.world.Arena, Sandstorm: a.sandstorm(), StartedAt: a.battle.startedAtText(), EndsAt: a.battle.endsAtText(),
		LinkUp: a.linked(), Viewers: len(a.viewers),
		LeadChanges: a.battle.lead.Changes, BiggestLead: a.battle.lead.Biggest,
		Factions: map[Faction]Totals{FactionGopherz: ours, FactionCrustaceanz: {}},
		Ace:      a.battle.ace, ClassAces: a.battle.classAces, Veteran: a.battle.veteran,
		Runtime: map[Faction]Runtime{FactionGopherz: a.battle.runtime},
		Meters:  map[Faction]Meter{FactionGopherz: a.Meter()},
	}
	for _, crate := range []*powerUp{a.crate(airdropGopherz), a.crate(airdropCrustaceanz)} {
		if crate.waiting {
			b.Airdrop = &Airdrop{X: crate.x, Y: crate.y, Kind: powerUpNames[crate.kind]}
		}
	}
	if a.battle.rttSamples > 0 {
		b.AverageLinkRTTMillis = a.battle.rttSum / float64(a.battle.rttSamples)
	}
	if a.linked() && a.peer.rttMillis > 0 {
		rtt := a.peer.rttMillis
		b.LinkRTTMillis = &rtt
	}

	return b
}

// withPeer adds Crustaceanz's stats to our side of a battle. Its meter is left out unless linked.
func withPeer(b Battle, theirs *LinkStats, linked bool) Battle {
	if theirs == nil {
		return b
	}
	b.Factions = map[Faction]Totals{FactionGopherz: b.Factions[FactionGopherz], FactionCrustaceanz: theirs.Totals}
	b.Runtime = map[Faction]Runtime{FactionGopherz: b.Runtime[FactionGopherz], FactionCrustaceanz: theirs.Runtime}
	b.Viewers += theirs.Viewers
	b.Ace = betterAce(b.Ace, theirs.Ace)
	b.ClassAces = betterAces(b.ClassAces, theirs.ClassAces)
	b.Veteran = betterVeteran(b.Veteran, theirs.Veteran)
	if linked {
		b.Meters = map[Faction]Meter{FactionGopherz: b.Meters[FactionGopherz], FactionCrustaceanz: theirs.Meter}
	}

	return b
}

// betterAce keeps the ace with more kills, or the one that got there first.
func betterAce(x, y *Ace) *Ace {
	if x == nil || (y != nil && (y.Kills > x.Kills || (y.Kills == x.Kills && y.At < x.At))) {
		return y
	}

	return x
}

func betterVeteran(x, y *Veteran) *Veteran {
	if x == nil || (y != nil && y.Seconds > x.Seconds) {
		return y
	}

	return x
}

func heroIDs(b Battle) (ace, veteran uint32) {
	if b.Ace != nil {
		ace = b.Ace.ID
	}
	if b.Veteran != nil {
		veteran = b.Veteran.ID
	}

	return ace, veteran
}

// heroes are the IDs of the Ace and the Veteran as of the latest measure. The caller holds a lock.
func (a *Arena) heroes() (ace, veteran uint32) {
	return a.battle.aceID, a.battle.veteranID
}

func mustJSON(value any) []byte {
	data, err := json.Marshal(value)
	if err != nil {
		panic("arena: encode a link message: " + err.Error())
	}

	return data
}

func processCPUTime() time.Duration {
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
		return 0
	}

	return time.Duration(usage.Utime.Nano() + usage.Stime.Nano())
}

// residentBytes reads the process's resident memory from Linux's statm, falling back to what the
// Go runtime has mapped elsewhere.
func residentBytes(fallback uint64) uint64 {
	statm, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return fallback
	}

	fields := bytes.Fields(statm)
	if len(fields) < 2 {
		return fallback
	}

	pages, err := strconv.ParseUint(string(fields[1]), 10, 64)
	if err != nil {
		return fallback
	}

	return pages * uint64(max(os.Getpagesize(), 0))
}
