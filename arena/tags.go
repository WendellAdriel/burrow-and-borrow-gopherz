package arena

import (
	"encoding/json"
	"math/rand/v2"

	"app/protocol"
)

// tagWords are the words of protocol/tags.json.
type tagWords struct {
	Adjectives []string             `json:"adjectives"`
	Nouns      map[Faction][]string `json:"nouns"`
}

var words = mustTags()

func mustTags() tagWords {
	var t tagWords
	if err := json.Unmarshal(protocol.Tags, &t); err != nil {
		panic("arena: protocol/tags.json is invalid: " + err.Error())
	}

	return t
}

// Tag joins a troop's adjective and noun, such as "Brave Gopher".
func Tag(faction Faction, adjective, noun uint8) string {
	nouns := words.Nouns[faction]
	if int(adjective) >= len(words.Adjectives) || int(noun) >= len(nouns) {
		return "?"
	}

	return words.Adjectives[adjective] + " " + nouns[noun]
}

// randomTag picks a tag for a new troop of the faction.
func randomTag(faction Faction) (adjective, noun uint8) {
	return uint8(rand.IntN(len(words.Adjectives))), uint8(rand.IntN(len(words.Nouns[faction]))) //nolint:gosec // G115: tags.json holds at most 256 words per list.
}
