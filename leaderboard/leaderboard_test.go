package leaderboard

import (
	"slices"
	"testing"

	"app/arena"
)

func entry(name string, faction arena.Faction, score uint32) Entry {
	return Entry{Name: name, Faction: faction, Score: score}
}

func TestTheBoardKeepsEachPlayersBestScorePerFaction(t *testing.T) {
	b := New()
	b.Record(entry("Ada", arena.FactionGopherz, 40))
	b.Record(entry("Ada", arena.FactionCrustaceanz, 90))
	b.Record(entry("Ada", arena.FactionGopherz, 70))
	b.Record(entry("Ada", arena.FactionGopherz, 55))

	want := []Entry{entry("Ada", arena.FactionCrustaceanz, 90), entry("Ada", arena.FactionGopherz, 70)}
	if !slices.Equal(b.entries, want) {
		t.Fatalf("board = %v, want %v", b.entries, want)
	}
}

func TestOnlyScoresAboveTheLastPlaceJoinAFullBoard(t *testing.T) {
	b := New()
	for i := range Size {
		b.Record(entry(string(rune('a'+i)), arena.FactionGopherz, uint32(100+i)))
	}
	b.Record(entry("tied", arena.FactionGopherz, 100))
	b.Record(entry("high", arena.FactionCrustaceanz, 101))

	if len(b.entries) != Size || slices.ContainsFunc(b.entries, func(e Entry) bool { return e.Name == "tied" || e.Name == "a" }) ||
		!slices.Contains(b.entries, entry("high", arena.FactionCrustaceanz, 101)) {
		t.Fatalf("board = %v, want %d entries with the old last place and the tie left out", b.entries, Size)
	}
}

func TestOnlyChangedEntriesStillOnTheBoardWaitToBeSaved(t *testing.T) {
	b := New()
	for i := range Size {
		b.Record(entry(string(rune('a'+i)), arena.FactionGopherz, uint32(100+i)))
	}
	b.takeUnsaved()
	b.Record(entry("j", arena.FactionGopherz, 109))
	b.Record(entry("c", arena.FactionGopherz, 300))
	b.Record(entry("new", arena.FactionCrustaceanz, 150))

	got := b.takeUnsaved()
	slices.SortFunc(got, func(x, y Entry) int { return int(y.Score) - int(x.Score) })
	want := []Entry{entry("c", arena.FactionGopherz, 300), entry("new", arena.FactionCrustaceanz, 150)}
	if !slices.Equal(got, want) {
		t.Fatalf("unsaved = %v, want %v", got, want)
	}
	if again := b.takeUnsaved(); len(again) != 0 {
		t.Fatalf("unsaved after taking = %v, want none", again)
	}
}
