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

	scores := a.scores(&m)

	meterMessage, err := json.Marshal(MeterMessage{Type: "meter", Gopherz: &m})
	if err != nil {
		return fmt.Errorf("arena: encode meter: %w", err)
	}
	scoresMessage, err := json.Marshal(scores)
	if err != nil {
		return fmt.Errorf("arena: encode scores: %w", err)
	}

	a.meter.measuredAt, a.meter.cpuTime = now, cpuTime
	a.meter.latest.Store(&m)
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

// scores counts Gopherz and ranks the top scorers, filling in m's headcount.
func (a *Arena) scores(m *Meter) Scores {
	a.mu.RLock()
	defer a.mu.RUnlock()

	side := FactionScore{Players: len(a.players)}
	ranked := make([]*Fighter, 0, len(a.players))
	for _, p := range a.players {
		side.Score += p.score
		if !p.Bot {
			side.Humans++
		}
		ranked = append(ranked, p)
	}
	m.Players = side.Players

	slices.SortFunc(ranked, func(x, y *Fighter) int {
		return cmp.Or(cmp.Compare(y.score, x.score), cmp.Compare(x.ID, y.ID))
	})
	top := make([]Leader, 0, topScores)
	for _, p := range ranked[:min(len(ranked), topScores)] {
		top = append(top, Leader{Name: a.nameOf(p.ID), Faction: FactionGopherz, Score: p.score, Bot: p.Bot})
	}

	return Scores{Type: "scores", Factions: map[Faction]FactionScore{FactionGopherz: side, FactionCrustaceanz: {}}, Top: top}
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
