package tracequery

import (
	"cmp"
	"slices"
)

// sortedKeys returns m's keys in ascending order. Every float sum, first-wins
// choice or tie that reads a map walks it in this order, never in Go's map
// iteration order: the runtime randomises that order per loop, float addition
// is not associative, and the payload digests (publication ids) are taken over
// the printed sums, so two identical runs published different last digits and
// therefore different digests (R-378-7 §6, instrument finding F2). The keys of
// the maps this is used on are the producers' typed identities (thread / CPU
// bucket keys, CPU numbers, accumulation group keys), so the walk is fixed by
// what a row is, not by what it measures.
func sortedKeys[K cmp.Ordered, V any](m map[K]V) []K {
	keys := make([]K, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
