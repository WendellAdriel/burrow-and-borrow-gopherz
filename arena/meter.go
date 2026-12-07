package arena

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"slices"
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
	topScores    = 10
)

// meter counts the arena's work between measurements.
type meter struct {
	steps     atomic.Uint64
	stepNanos atomic.Int64
	bytes     atomic.Int64

	measuredAt time.Time
	cpuTime    time.Duration

	latest   atomic.Pointer[Meter]
	stats    atomic.Pointer[Stats]
	messages atomic.Pointer[[][]byte]
}

func (m *meter) step(took time.Duration) {
	m.steps.Add(1)
	m.stepNanos.Add(took.Nanoseconds())
}

// Measure refreshes the meter and the scores. A tick runs it once a second.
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
	scores, stats, named := a.tally(&m)
	var toPeer [][]byte
	if a.linked() {
		toPeer = [][]byte{
			mustJSON(LinkScores{Type: "scores", Players: a.linkScores()}),
			mustJSON(LinkMeter{Type: "meter", Meter: m}),
		}
		for _, message := range toPeer {
			a.peer.session.send(websocket.MessageText, message)
		}
	}
	a.mu.Unlock()
	if a.config.Record != nil {
		for _, leader := range named {
			a.config.Record(leader)
		}
	}

	meterMessage, err := json.Marshal(MeterMessage{Type: "meter", Gopherz: stats.Meters[FactionGopherz].ref(), Crustaceanz: stats.Meters[FactionCrustaceanz].ref(), LinkRTTMillis: stats.LinkRTTMillis})
	if err != nil {
		return fmt.Errorf("arena: encode meter: %w", err)
	}
	scoresMessage, err := json.Marshal(scores)
	if err != nil {
		return fmt.Errorf("arena: encode scores: %w", err)
	}

	a.meter.measuredAt, a.meter.cpuTime = now, cpuTime
	a.meter.latest.Store(&m)
	a.meter.stats.Store(&stats)
	a.meter.messages.Store(&[][]byte{meterMessage, scoresMessage})

	return nil
}

// Meter returns the latest measurement.
func (a *Arena) Meter() Meter {
	if m := a.meter.latest.Load(); m != nil {
		return *m
	}

	return Meter{}
}

func (a *Arena) meterMessages() [][]byte {
	if messages := a.meter.messages.Load(); messages != nil {
		return *messages
	}

	return nil
}

// tally counts both factions and ranks the top scorers across the arena, filling in m's
// headcount. It also returns every human who picked a name. The caller holds the write lock.
func (a *Arena) tally(m *Meter) (Scores, Stats, []Leader) {
	ours := FactionScore{Players: len(a.players)}
	top := make([]Leader, 0, len(a.players)+len(a.peer.scores))
	for _, p := range a.players {
		ours.Score += p.score
		if !p.Bot {
			ours.Humans++
		}
		top = append(top, Leader{Name: a.nameOf(p.ID), Faction: FactionGopherz, Score: p.score, Bot: p.Bot})
	}
	m.Players = ours.Players

	var theirs FactionScore
	for _, p := range a.peer.scores {
		theirs.Score += p.Score
		theirs.Players++
		if !p.Bot {
			theirs.Humans++
		}
		top = append(top, Leader{Name: p.Name, Faction: FactionCrustaceanz, Score: p.Score, Bot: p.Bot})
	}

	named := slices.DeleteFunc(slices.Clone(top), func(l Leader) bool {
		return l.Bot || l.Name == anonymousName || l.Name == peerAnonymousName
	})
	slices.SortFunc(top, func(x, y Leader) int {
		return cmp.Or(cmp.Compare(y.Score, x.Score), cmp.Compare(x.Faction, y.Faction), cmp.Compare(x.Name, y.Name))
	})
	factions := map[Faction]FactionScore{FactionGopherz: ours, FactionCrustaceanz: theirs}
	stats := Stats{LinkUp: a.linked(), Factions: factions, Meters: map[Faction]Meter{FactionGopherz: *m}}
	if a.peer.meter != nil {
		stats.Meters[FactionCrustaceanz] = *a.peer.meter
	}
	if a.linked() && a.peer.rttMillis > 0 {
		rtt := a.peer.rttMillis
		stats.LinkRTTMillis = &rtt
	}

	return Scores{Type: "scores", Factions: factions, Top: top[:min(len(top), topScores)]}, stats, named
}

// linkScores lists every Gopher's score for the peer. The caller holds a lock.
func (a *Arena) linkScores() []LinkScore {
	scores := make([]LinkScore, 0, len(a.players))
	for _, p := range a.players {
		scores = append(scores, LinkScore{ID: p.ID, Name: a.nameOf(p.ID), Score: p.score, Bot: p.Bot})
	}

	return scores
}

// Stats returns the latest snapshot of the shared arena for GET /stats.
func (a *Arena) Stats() Stats {
	if stats := a.meter.stats.Load(); stats != nil {
		return *stats
	}

	return Stats{Factions: map[Faction]FactionScore{FactionGopherz: {}, FactionCrustaceanz: {}}, Meters: map[Faction]Meter{}}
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
