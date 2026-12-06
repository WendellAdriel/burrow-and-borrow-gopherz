package arena

import (
	"slices"
	"strings"
	"unicode"
)

// The word lists come from Gopher Swarm and match the client's src/lib/names.ts and the
// Crustaceanz server, so every repo refuses the same names.

// offensiveParts are rejected anywhere inside a word, even when dots, spaces or digits hide them,
// as in "n.a.z.i" or "sh1t".
var offensiveParts = []string{
	"bastard", "bitch", "dildo", "faggot", "fuck", "hitler", "jizz", "nigg",
	"penis", "porn", "pussy", "retard", "shit", "slut", "tranny", "twat", "vagina", "whore",
}

// offensiveWords are rejected only as whole words, because they hide inside ordinary names such
// as "Cass", "Peacock" or "Scunthorpe".
var offensiveWords = []string{
	"anal", "ass", "asshole", "chink", "cock", "cum", "cunt", "dick", "dyke", "fag",
	"fags", "kike", "nazi", "nazis", "rape", "spic", "tit", "tits", "wank", "cunts", "dicks",
}

var lookalikes = strings.NewReplacer("0", "o", "1", "i", "3", "e", "4", "a", "5", "s", "7", "t", "@", "a", "$", "s", "!", "i")

// isOffensive reports whether name reads as a slur or profanity once its lookalike characters
// become the letters they stand for. Other digits, in any script, and combining marks are dropped
// rather than splitting a word.
func isOffensive(name string) bool {
	plain := strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) || unicode.IsMark(r) {
			return -1
		}

		return r
	}, lookalikes.Replace(strings.ToLower(name)))
	words := spelledOut(strings.FieldsFunc(plain, func(r rune) bool { return !unicode.IsLetter(r) }))

	for _, word := range words {
		if slices.Contains(offensiveWords, word) || slices.ContainsFunc(offensiveParts, func(part string) bool {
			return strings.Contains(word, part)
		}) {
			return true
		}
	}

	return false
}

// spelledOut joins runs of single letters into one word, so "f u c k" is checked as "fuck" while
// "Push It" stays two words.
func spelledOut(words []string) []string {
	var joined []string
	run := ""
	for _, word := range words {
		if len([]rune(word)) == 1 {
			run += word

			continue
		}
		if run != "" {
			joined, run = append(joined, run), ""
		}
		joined = append(joined, word)
	}
	if run != "" {
		joined = append(joined, run)
	}

	return joined
}
