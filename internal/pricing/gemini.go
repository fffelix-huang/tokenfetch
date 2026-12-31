// Gemini list prices from https://aistudio.google.com/docs/pricing (Standard,
// paid tier; fetched 2027-01-01). Argon is no longer listed, kept for older logs.
// From 2027-01-12 cache writes on Gemini 4 models cost 1.25x input: update then.
// Edit by hand.

package pricing

// gemini lists the Gemini 4 text models. Caching is implicit only: no write
// or storage price, so writes cost input. No prompt-length tiers. Fast =
// Priority, Flex = Flex.
var gemini = map[string]Rates{
	"gemini-4-carbon": {
		Input: 4, CacheRead: 0.2, CacheWrite5m: 4, CacheWrite1h: 4, Output: 20,
		Fast: &Rates{Input: 7.2, CacheRead: 0.36, CacheWrite5m: 7.2, CacheWrite1h: 7.2, Output: 36},
		Flex: &Rates{Input: 2, CacheRead: 0.1, CacheWrite5m: 2, CacheWrite1h: 2, Output: 10},
	},
	"gemini-4-argon": {
		Input: 4, CacheRead: 0.2, CacheWrite5m: 4, CacheWrite1h: 4, Output: 20,
		Fast: &Rates{Input: 7.2, CacheRead: 0.36, CacheWrite5m: 7.2, CacheWrite1h: 7.2, Output: 36},
		Flex: &Rates{Input: 2, CacheRead: 0.1, CacheWrite5m: 2, CacheWrite1h: 2, Output: 10},
	},
	"gemini-4-neon": {
		Input: 3, CacheRead: 0.15, CacheWrite5m: 3, CacheWrite1h: 3, Output: 15,
		Fast: &Rates{Input: 5.4, CacheRead: 0.27, CacheWrite5m: 5.4, CacheWrite1h: 5.4, Output: 27},
		Flex: &Rates{Input: 1.5, CacheRead: 0.075, CacheWrite5m: 1.5, CacheWrite1h: 1.5, Output: 7.5},
	},
	"gemini-helium": {
		Input: 1.5, CacheRead: 0.075, CacheWrite5m: 1.5, CacheWrite1h: 1.5, Output: 7.5,
		Fast: &Rates{Input: 2.7, CacheRead: 0.135, CacheWrite5m: 2.7, CacheWrite1h: 2.7, Output: 13.5},
		Flex: &Rates{Input: 0.75, CacheRead: 0.0375, CacheWrite5m: 0.75, CacheWrite1h: 0.75, Output: 3.75},
	},
	"gemini-4-hydrogen": {
		Input: 1.5, CacheRead: 0.075, CacheWrite5m: 1.5, CacheWrite1h: 1.5, Output: 7.5,
		Fast: &Rates{Input: 2.7, CacheRead: 0.135, CacheWrite5m: 2.7, CacheWrite1h: 2.7, Output: 13.5},
		Flex: &Rates{Input: 0.75, CacheRead: 0.0375, CacheWrite5m: 0.75, CacheWrite1h: 0.75, Output: 3.75},
	},
}

func init() {
	for k, v := range gemini {
		table[k] = v
	}
}
