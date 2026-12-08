package arena

import (
	"testing"
	"time"
)

func peerStats(a *Arena, process string, kills int, final bool) LinkStats {
	return LinkStats{Type: "stats", Battle: a.battle.id, Process: process, Final: final, Totals: Totals{Kills: kills, Deaths: 1}}
}

// endHour rolls the arena over to the next battle and returns the clock.
func endHour(t *testing.T, a *Arena, c *clock) {
	t.Helper()
	c.now = time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)
	a.Step()
}

func TestAFinishedBattleWaitsForTheFinalStatsThenSavesTheWinner(t *testing.T) {
	a, c := newArenaAt(t, 0, time.Date(2026, 12, 7, 14, 59, 0, 0, time.UTC))
	a.mu.Lock()
	a.heard(peerStats(a, "p1", 3, false))
	a.battle.totals.Kills = 5
	ended := a.battle.id
	a.mu.Unlock()

	endHour(t, a, c)
	if records := a.TakeRecords(); len(records) != 0 {
		t.Fatalf("records %+v before the final stats, want none", records)
	}

	a.mu.Lock()
	final := peerStats(a, "p1", 7, true)
	final.Battle = ended
	a.textMessage(mustJSON(final))()
	a.mu.Unlock()

	records := a.TakeRecords()
	if len(records) != 1 || !records[0].Finished || records[0].Partial || records[0].Stats.ID != ended {
		t.Fatalf("records %+v, want the ended battle, finished and whole", records)
	}
	if got := records[0]; got.Winner() != "crustaceanz" || got.Stats.Factions[FactionCrustaceanz].Kills != 7 {
		t.Fatalf("winner %s with %d Crustaceanz kills, want crustaceanz with 7", got.Winner(), got.Stats.Factions[FactionCrustaceanz].Kills)
	}
}

func TestWithoutFinalStatsWithinFiveSecondsTheBattleSavesPartial(t *testing.T) {
	a, c := newArenaAt(t, 0, time.Date(2026, 12, 7, 14, 59, 0, 0, time.UTC))
	a.mu.Lock()
	a.heard(peerStats(a, "p1", 3, false))
	a.battle.totals.Kills = 3
	a.mu.Unlock()

	endHour(t, a, c)
	c.now = c.now.Add(finalWait - time.Millisecond)
	if records := a.TakeRecords(); len(records) != 0 {
		t.Fatal("saved before the 5 s wait ended")
	}
	c.now = c.now.Add(time.Millisecond)

	records := a.TakeRecords()
	if len(records) != 1 || !records[0].Partial || records[0].Winner() != "draw" || records[0].Stats.Factions[FactionCrustaceanz].Kills != 3 {
		t.Fatalf("records %+v, want a partial draw with the last heard 3 kills", records)
	}
}

func TestANewCrustaceanzProcessCarriesTheEarlierTotalsOver(t *testing.T) {
	a := newArena(t, 0)
	a.mu.Lock()
	defer a.mu.Unlock()

	a.heard(peerStats(a, "p1", 4, false))
	a.heard(peerStats(a, "p1", 6, false))
	a.heard(peerStats(a, "p2", 2, false))

	if got := a.merged().Factions[FactionCrustaceanz]; got.Kills != 8 || got.Deaths != 2 {
		t.Fatalf("totals %+v, want the first process's 6 kills plus the new one's 2, and 2 deaths", got)
	}
}

func TestEveryMinuteAddsOneTimelinePointAndACheckpoint(t *testing.T) {
	a, c := newArenaAt(t, 0, time.Date(2026, 12, 7, 14, 30, 10, 0, time.UTC))
	if err := a.Measure(); err != nil {
		t.Fatal(err)
	}
	if err := a.Measure(); err != nil {
		t.Fatal(err)
	}
	records := a.TakeRecords()
	if len(records) != 1 || len(records[0].Timeline) != 1 || records[0].Timeline[0].Minute != 30 || records[0].Finished {
		t.Fatalf("records %+v, want one running checkpoint with minute 30", records)
	}

	c.now = c.now.Add(time.Minute)
	if err := a.Measure(); err != nil {
		t.Fatal(err)
	}
	if records = a.TakeRecords(); len(records) != 1 || len(records[0].Timeline) != 2 {
		t.Fatalf("records %+v, want a second point a minute later", records)
	}
}

func TestResumingACheckpointAddsItsTotalsOnce(t *testing.T) {
	a := newArena(t, 0)
	saved := Record{
		Stats: Battle{ID: a.battle.id, Factions: map[Faction]Totals{
			FactionGopherz:     {Kills: 5, Deaths: 2, Fielded: 22, AverageLifespanSeconds: 30},
			FactionCrustaceanz: {Kills: 2, Deaths: 5},
		}},
		Timeline:    []Point{{Minute: 10}, {Minute: 11}},
		PeerProcess: "p1",
	}
	a.Resume(saved)
	a.Resume(Record{Stats: Battle{ID: a.battle.id - 3600, Factions: map[Faction]Totals{FactionGopherz: {Kills: 99}}}})

	a.mu.Lock()
	a.heard(peerStats(a, "p2", 1, false))
	b := a.merged()
	a.mu.Unlock()
	if got := b.Factions[FactionGopherz]; got.Kills != 5 || got.Fielded != 22 || got.AverageLifespanSeconds != 30 {
		t.Fatalf("Gopherz %+v, want the checkpoint's totals and nothing from another battle", got)
	}
	if got := b.Factions[FactionCrustaceanz].Kills; got != 3 {
		t.Fatalf("%d Crustaceanz kills, want the checkpoint's 2 carried plus 1 from its new process", got)
	}
	if len(a.battle.timeline) != 2 {
		t.Fatalf("timeline %+v, want the checkpoint's 2 points", a.battle.timeline)
	}
}

func TestResumingAfterTheNewCrustaceanzProcessReportedCountsEachProcessOnce(t *testing.T) {
	a := newArena(t, 0)
	a.mu.Lock()
	a.heard(peerStats(a, "p2", 1, false))
	a.heard(peerStats(a, "p2", 2, false))
	a.mu.Unlock()

	a.Resume(Record{
		Stats:       Battle{ID: a.battle.id, Factions: map[Faction]Totals{FactionCrustaceanz: {Kills: 10, Deaths: 3}}},
		PeerProcess: "p1",
	})
	a.mu.Lock()
	a.heard(peerStats(a, "p2", 3, false))
	got := a.merged().Factions[FactionCrustaceanz].Kills
	a.mu.Unlock()

	if got != 13 {
		t.Fatalf("%d Crustaceanz kills, want the saved process's 10 plus the new one's latest 3", got)
	}
}

func TestTwoBattlesEndingBeforeASaveAreBothKept(t *testing.T) {
	a, c := newArenaAt(t, 0, time.Date(2026, 12, 7, 14, 59, 0, 0, time.UTC))
	first := a.BattleID()
	endHour(t, a, c)
	second := a.BattleID()
	c.now = time.Date(2026, 12, 7, 16, 0, 0, 0, time.UTC)
	a.Step()
	c.now = c.now.Add(finalWait)

	records := a.TakeRecords()
	if len(records) != 2 || records[0].Stats.ID != first || records[1].Stats.ID != second || !records[0].Finished || !records[1].Finished {
		t.Fatalf("records %+v, want both ended battles finished", records)
	}
}

func TestACheckpointResumesIntoTheBattleThatEndedSinceTheRestart(t *testing.T) {
	a, c := newArenaAt(t, 0, time.Date(2026, 12, 7, 14, 59, 0, 0, time.UTC))
	ended := a.BattleID()
	a.mu.Lock()
	a.battle.totals.Kills = 1
	a.mu.Unlock()
	endHour(t, a, c)

	saved := Record{
		Stats: Battle{ID: ended, Factions: map[Faction]Totals{
			FactionGopherz: {Kills: 9}, FactionCrustaceanz: {Kills: 4},
		}},
		Timeline:    []Point{{Minute: 40}},
		PeerProcess: "p1",
	}
	if !a.Resume(saved) {
		t.Fatal("the ended battle was not resumed")
	}
	c.now = c.now.Add(finalWait)

	records := a.TakeRecords()
	if len(records) != 1 || records[0].Stats.Factions[FactionGopherz].Kills != 10 || records[0].Stats.Factions[FactionCrustaceanz].Kills != 4 {
		t.Fatalf("records %+v, want 9 saved plus 1 Gopherz kills and the saved 4 Crustaceanz kills", records)
	}
	if records[0].Timeline[0].Minute != 40 {
		t.Fatalf("timeline %+v, want it to start from the checkpoint", records[0].Timeline)
	}
}

func TestAResumedHeroKeepsItsTagButMarksNoTroop(t *testing.T) {
	a := newArena(t, 0)
	a.Resume(Record{Stats: Battle{ID: a.battle.id, Ace: &Ace{ID: 7, Tag: "GO-7", Faction: FactionGopherz, Kills: 9}}})

	a.mu.Lock()
	defer a.mu.Unlock()
	if ace := a.battle.ace; ace == nil || ace.Tag != "GO-7" || ace.ID != 0 {
		t.Fatalf("ace %+v, want GO-7 with no troop ID", ace)
	}
}

func TestResumingACheckpointKeepsPerClassTotalsAndAcesOfBothSides(t *testing.T) {
	a := newArena(t, 0)
	gopher := &Ace{Tag: "Brave Gopher", Faction: FactionGopherz, Class: "heavy", Kills: 4, At: 10}
	crab := &Ace{ID: enemy, Tag: "Calm Crab", Faction: FactionCrustaceanz, Class: "sniper", Kills: 6, At: 20}
	var ours, theirs PerClass[ClassTotals]
	ours.Heavy, theirs.Sniper = ClassTotals{Fielded: 2, Kills: 4, Deaths: 1}, ClassTotals{Fielded: 3, Kills: 6}
	a.Resume(Record{
		Stats: Battle{
			ID: a.battle.id,
			Factions: map[Faction]Totals{
				FactionGopherz:     {Kills: 4, Deaths: 6, Classes: ours},
				FactionCrustaceanz: {Kills: 6, Deaths: 4, Classes: theirs},
			},
			Ace:       crab,
			ClassAces: PerClass[*Ace]{Heavy: gopher, Sniper: crab},
		},
		PeerProcess: "gone",
	})

	a.mu.Lock()
	b := a.merged()
	a.mu.Unlock()
	if b.Factions[FactionGopherz].Classes.Heavy.Kills != 4 || b.Factions[FactionCrustaceanz].Classes.Sniper.Kills != 6 {
		t.Fatalf("per class %+v, want both sides' saved class totals", b.Factions)
	}
	if b.ClassAces.Heavy == nil || b.ClassAces.Heavy.Tag != "Brave Gopher" || b.ClassAces.Sniper == nil || b.ClassAces.Sniper.Tag != "Calm Crab" {
		t.Fatalf("class aces %+v, want the saved heavy Gopher and sniper Crab", b.ClassAces)
	}
	a.mu.Lock()
	stats := a.linkStats(false)
	a.mu.Unlock()
	if stats.Ace == nil || stats.Ace.Tag != "Brave Gopher" {
		t.Fatalf("our ace %+v, want the saved heavy Gopher though the saved overall Ace was a Crab", stats.Ace)
	}
}

func TestAResumedBattleKeepsTheTotalsOfACrustaceanzProcessThatReportsAgain(t *testing.T) {
	a := newArena(t, 0)
	a.mu.Lock()
	a.heard(peerStats(a, "p1", 100, false))
	a.heard(peerStats(a, "p2", 5, false))
	a.checkpoint(a.merged())
	saved := *a.saved
	a.mu.Unlock()

	restarted := newArena(t, 0)
	if !restarted.Resume(saved) {
		t.Fatal("the restarted arena did not take its running battle's checkpoint")
	}
	restarted.mu.Lock()
	defer restarted.mu.Unlock()
	restarted.heard(peerStats(restarted, "p2", 6, false))

	if got := restarted.merged().Factions[FactionCrustaceanz].Kills; got != 106 {
		t.Fatalf("%d Crustaceanz kills, want p1's 100 plus p2's latest 6", got)
	}
}
