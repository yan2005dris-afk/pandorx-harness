package domain

import (
	"unicode"
)

// HeuristicCounter is a deterministic, CGO-free token estimator calibrated
// for English, Spanish, and code. It uses a word-based heuristic with
// adjustments for punctuation, digits, and non-ASCII characters.
//
// The estimator approximates ~4 chars/token as a baseline but refines using
// word boundaries, special characters, and code-specific patterns.
type HeuristicCounter struct{}

// Ensure HeuristicCounter implements TokenCounter at compile time.
var _ TokenCounter = (*HeuristicCounter)(nil)

// CountTokens returns the estimated number of tokens in the given text.
//
// Algorithm:
//   - Split text into words by whitespace.
//   - Each word counts as 1 token.
//   - Words longer than 4 characters add +1 token per 4-char segment.
//   - Punctuation clusters and digits add fractional tokens.
//   - Non-ASCII (CJK, etc.) characters count as ~1.5 tokens each.
//   - Empty input returns 0.
func (hc *HeuristicCounter) CountTokens(text string) int {
	if text == "" {
		return 0
	}

	tokens := 0
	runes := []rune(text)
	n := len(runes)

	i := 0
	for i < n {
		r := runes[i]

		// Skip whitespace; it doesn't add tokens directly.
		if unicode.IsSpace(r) {
			i++
			continue
		}

		// Collect a "word" (sequence of non-whitespace runes).
		start := i
		for i < n && !unicode.IsSpace(runes[i]) {
			i++
		}
		word := runes[start:i]
		wordLen := len(word)

		if wordLen == 0 {
			continue
		}

		// Check if the word contains non-ASCII characters.
		hasNonASCII := false
		cjkCount := 0
		punctCount := 0
		digitCount := 0
		alphaCount := 0

		for _, wr := range word {
			switch {
			case unicode.IsDigit(wr):
				digitCount++
			case unicode.IsPunct(wr) || unicode.IsSymbol(wr):
				punctCount++
			case wr > 127:
				hasNonASCII = true
				// CJK and similar scripts: each character ~1.5 tokens
				if (wr >= 0x4E00 && wr <= 0x9FFF) || // CJK unified
					(wr >= 0x3040 && wr <= 0x30FF) || // Hiragana/Katakana
					(wr >= 0xAC00 && wr <= 0xD7AF) { // Hangul
					cjkCount++
				} else {
					alphaCount++
				}
			default:
				alphaCount++
			}
		}

		if hasNonASCII && cjkCount > 0 {
			// CJK-heavy words: each CJK char ~1.5 tokens, others ~1 token
			tokens += cjkCount*3/2 + alphaCount + (punctCount+1)/2
		} else if hasNonASCII {
			// Non-ASCII but not CJK (e.g., accented Latin): slight overhead
			tokens += 1 + (wordLen+3)/4
		} else {
			// ASCII word: base 1 token + extra for length
			// Words <= 4 chars: 1 token
			// Words > 4 chars: 1 + (len-4)/4 additional tokens
			if wordLen <= 4 {
				tokens += 1
			} else {
				tokens += 1 + (wordLen-4+3)/4
			}
			// Punctuation clusters add a token if significant
			if punctCount > 2 {
				tokens += 1
			}
			// Long digit sequences (IDs, hashes) add tokens
			if digitCount > 8 {
				tokens += (digitCount - 8 + 7) / 8
			}
		}
	}

	if tokens == 0 {
		// Fallback: rough char-based estimate for edge cases
		tokens = (n + 3) / 4
	}

	return tokens
}

// NewHeuristicCounter returns a new HeuristicCounter ready for use.
func NewHeuristicCounter() *HeuristicCounter {
	return &HeuristicCounter{}
}
