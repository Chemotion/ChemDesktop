package core

import (
	"crypto/rand"
	_ "embed"
	"encoding/binary"
	"fmt"
	"strings"
)

// wordlistRaw is the "EFF Short Wordlist 1" by the Electronic Frontier
// Foundation, https://www.eff.org/dice, licensed under CC-BY 3.0
// (https://creativecommons.org/licenses/by/3.0/). Modified: the dice indices are
// stripped, and "yo-yo" is removed (1295 of the 1296 words remain) because its
// dash made a token look like five words. Same list as chemOrc's GUI tokens.
//
//go:embed wordlist.txt
var wordlistRaw string

var wordlist = strings.Fields(wordlistRaw)

// accessTokenWords is the number of words in an access token. Four words from
// 1295 give ~41 bits: unguessable within the auth lockout's throttle, yet short
// enough to read off the terminal and type into the login screen
// (e.g. "acid-zoom-crane-jolt").
const accessTokenWords = 4

// generateAccessToken returns a new access token of accessTokenWords
// dash-joined words chosen with crypto/rand. It fails rather than falling back
// to anything guessable.
func generateAccessToken() (string, error) {
	words := make([]string, accessTokenWords)
	for i := range words {
		idx, err := randomIndex(len(wordlist))
		if err != nil {
			return "", fmt.Errorf("secure random source unavailable: %w", err)
		}
		words[i] = wordlist[idx]
	}
	return strings.Join(words, "-"), nil
}

// normalizeAccessToken forgives the natural typing mistakes on the login screen:
// spaces or underscores instead of dashes, capitals, surrounding whitespace.
func normalizeAccessToken(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return r == '-' || r == ' ' || r == '_' || r == '\t'
	}), "-")
}

// randomIndex returns a uniform random int in [0, n) using rejection sampling
// (no modulo bias).
func randomIndex(n int) (int, error) {
	limit := (uint64(1) << 32) / uint64(n) * uint64(n)
	for {
		var b [4]byte
		if _, err := rand.Read(b[:]); err != nil {
			return 0, err
		}
		if v := uint64(binary.BigEndian.Uint32(b[:])); v < limit {
			return int(v % uint64(n)), nil
		}
	}
}
