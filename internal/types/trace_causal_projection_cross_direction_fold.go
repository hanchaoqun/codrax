package types

// trace_causal_projection_cross_direction_fold.go — HMC378 L8 (RE-B6(a),
// R-378-3 ④(b), R-378-5 §C Q6, R-378-8): the cross-direction pair entries of
// a Σ-valued ×N row, decided once, in the presentation merge.
//
// The engine mints one symmetric entry per pair of seats: on each seat, the
// overlap and the partner's line envelope, fix direction and support basis.
// A ×N merge of the projection replaces its members by one row with the
// members' line envelope, so every entry pointing at a member envelope points
// at no row any more, and the merged row kept only its first member's own
// entries. Both delivered faces (the reader's mutual sentences and the
// model's relation roster) resolve a partner by its exact line envelope, so
// the merged row's pairs reached neither.
//
// The fold, run once over the whole projection after the ×N merges:
//   - re-points every reciprocal entry toward a member of a Σ-merged row to
//     that row's own envelope, and gives the merged row the union of its
//     members' reciprocal entries;
//   - folds the entries of one row toward one partner by Σ per support
//     basis: entries with different bases stay apart, each with its own basis
//     (R-378-5 §C Q6; the pair's total is read by both faces through
//     TraceCausalProjectionCrossDirectionPairOverlap);
//   - cuts a folded pair above the smaller of its two rows' values, and
//     entries beyond the partner cap, on both rows of the pair, counting them
//     in CrossDirectionOverlapsOmitted.
//
// Only reciprocal member-level pairs are folded (the pair exists on both
// sides within traceCausalProjectionCrossDirectionPairTolerance), so both
// rows sum the same set. A member envelope that another row of the
// projection still publishes, or that two merged rows claim, keeps every
// entry as it was (the merged row is then not folded at all). Cover, union,
// mirror, cross-window maximum and state-ruler merges are not Σ-valued and
// are not folded. No value, rank, seat or row identity moves; only entries.

import (
	"math"
	"sort"
	"strings"
)

// traceCausalProjectionCrossDirectionPairTolerance is the engine's printed
// precision (%.3f) of one overlap: two entries of one pair agree within it.
const traceCausalProjectionCrossDirectionPairTolerance = 0.0005

// traceCausalProjectionCrossDirectionFoldMember is one member of a Σ-merged
// row as its pair entries knew it.
type traceCausalProjectionCrossDirectionFoldMember struct {
	lineStart, lineEnd int
	direction          string
	entries            []TraceCausalProjectionCrossDirectionOverlap
}

// traceCausalProjectionRecordCrossDirectionFoldMembers records the members of
// a ×N merge whose value is the members' sum, when any member carries a pair
// entry. A merge with any other value caliber records nothing (its entries
// keep today's bytes).
func traceCausalProjectionRecordCrossDirectionFoldMembers(aggregate *TraceCausalProjectionNode, nodes []TraceCausalProjectionNode, members []int) {
	aggregate.crossDirectionFoldMembers = nil
	if aggregate.MergedIntervalUnion || aggregate.MergedSameSegmentMirror || aggregate.MergedCrossWindowMax {
		return
	}
	if _, subset := traceCausalProjectionStateRulerSplit(nodes, members); len(subset) > 0 {
		return
	}
	var recorded []traceCausalProjectionCrossDirectionFoldMember
	carries := false
	for _, idx := range members {
		member := nodes[idx]
		recorded = append(recorded, traceCausalProjectionCrossDirectionFoldMember{
			lineStart: member.LineStart, lineEnd: member.LineEnd,
			direction: strings.TrimSpace(member.FixDirection),
			entries:   append([]TraceCausalProjectionCrossDirectionOverlap(nil), member.CrossDirectionOverlaps...),
		})
		carries = carries || len(member.CrossDirectionOverlaps) > 0
	}
	if carries {
		aggregate.crossDirectionFoldMembers = recorded
	}
}

type traceCausalProjectionCrossDirectionKey struct {
	subject    string
	start, end int
	direction  string
}

type traceCausalProjectionCrossDirectionEnvelope struct {
	start, end int
}

type traceCausalProjectionCrossDirectionLevel struct {
	key     traceCausalProjectionCrossDirectionKey
	entries []TraceCausalProjectionCrossDirectionOverlap
}

// traceCausalProjectionFoldCrossDirectionOverlaps is the one fold pass (see
// the file header). It runs after every ×N merge of the relevance buckets and
// before the semantic display copies adopt their seats' rosters.
func traceCausalProjectionFoldCrossDirectionOverlaps(out *TraceCausalProjection) {
	lanes := []*[]TraceCausalProjectionNode{
		&out.PrimaryRootCauses,
		&out.OnChainCauses,
		&out.SupportingHops,
		&out.AdjacentCauses,
		&out.BackgroundCauses,
	}
	var rows []*TraceCausalProjectionNode
	for _, lane := range lanes {
		for i := range *lane {
			rows = append(rows, &(*lane)[i])
		}
	}
	defer func() {
		for _, row := range rows {
			row.crossDirectionFoldMembers = nil
		}
		for i := range out.SemanticSpans {
			out.SemanticSpans[i].crossDirectionFoldMembers = nil
		}
	}()
	envelopeOK := func(start, end int) bool { return start > 0 && end >= start }
	rowKey := func(row *TraceCausalProjectionNode) traceCausalProjectionCrossDirectionKey {
		return traceCausalProjectionCrossDirectionKey{
			subject: traceCausalProjectionCanonicalNode(row.Subject),
			start:   row.LineStart, end: row.LineEnd,
			direction: strings.TrimSpace(row.FixDirection),
		}
	}
	// Member keys of every Σ-merged row, with the envelope of the row that
	// owns them; a key two rows claim with different envelopes is ambiguous.
	owner := map[traceCausalProjectionCrossDirectionKey]traceCausalProjectionCrossDirectionEnvelope{}
	ambiguous := map[traceCausalProjectionCrossDirectionKey]bool{}
	byPlace := map[[3]any][]traceCausalProjectionCrossDirectionKey{}
	for _, row := range rows {
		if len(row.crossDirectionFoldMembers) == 0 {
			continue
		}
		subject := traceCausalProjectionCanonicalNode(row.Subject)
		env := traceCausalProjectionCrossDirectionEnvelope{row.LineStart, row.LineEnd}
		for _, member := range row.crossDirectionFoldMembers {
			key := traceCausalProjectionCrossDirectionKey{subject, member.lineStart, member.lineEnd, member.direction}
			if subject == "" || !envelopeOK(member.lineStart, member.lineEnd) || !envelopeOK(env.start, env.end) || member.direction == "" {
				ambiguous[key] = true
				continue
			}
			if prior, ok := owner[key]; ok && prior != env {
				ambiguous[key] = true
			}
			owner[key] = env
			place := [3]any{subject, member.lineStart, member.lineEnd}
			byPlace[place] = append(byPlace[place], key)
		}
	}
	if len(owner) == 0 {
		return
	}
	// A row that is no merge and still sits at a member's place keeps the
	// entries that point there: the member key is contested.
	for _, row := range rows {
		if len(row.crossDirectionFoldMembers) > 0 {
			continue
		}
		key := rowKey(row)
		for _, memberKey := range byPlace[[3]any{key.subject, key.start, key.end}] {
			if key.direction == "" || key.direction == memberKey.direction {
				ambiguous[memberKey] = true
			}
		}
	}
	folding := map[*TraceCausalProjectionNode]bool{}
	for _, row := range rows {
		if len(row.crossDirectionFoldMembers) == 0 {
			continue
		}
		subject := traceCausalProjectionCanonicalNode(row.Subject)
		ok := true
		for _, member := range row.crossDirectionFoldMembers {
			if ambiguous[traceCausalProjectionCrossDirectionKey{subject, member.lineStart, member.lineEnd, member.direction}] {
				ok = false
				break
			}
		}
		folding[row] = ok
	}
	owned := map[traceCausalProjectionCrossDirectionKey]traceCausalProjectionCrossDirectionEnvelope{}
	for _, row := range rows {
		if !folding[row] {
			continue
		}
		subject := traceCausalProjectionCanonicalNode(row.Subject)
		for _, member := range row.crossDirectionFoldMembers {
			key := traceCausalProjectionCrossDirectionKey{subject, member.lineStart, member.lineEnd, member.direction}
			owned[key] = owner[key]
		}
	}
	if len(owned) == 0 {
		return
	}
	// Member-level entry lists, for the reciprocity check: a folding row's
	// recorded members, every other row as itself.
	levelEntries := map[traceCausalProjectionCrossDirectionKey][][]TraceCausalProjectionCrossDirectionOverlap{}
	levelsOf := func(row *TraceCausalProjectionNode) []traceCausalProjectionCrossDirectionLevel {
		if !folding[row] {
			return []traceCausalProjectionCrossDirectionLevel{{key: rowKey(row), entries: row.CrossDirectionOverlaps}}
		}
		subject := traceCausalProjectionCanonicalNode(row.Subject)
		levels := make([]traceCausalProjectionCrossDirectionLevel, 0, len(row.crossDirectionFoldMembers))
		for _, member := range row.crossDirectionFoldMembers {
			levels = append(levels, traceCausalProjectionCrossDirectionLevel{
				key:     traceCausalProjectionCrossDirectionKey{subject, member.lineStart, member.lineEnd, member.direction},
				entries: member.entries,
			})
		}
		return levels
	}
	for _, row := range rows {
		for _, level := range levelsOf(row) {
			levelEntries[level.key] = append(levelEntries[level.key], level.entries)
		}
	}
	reciprocal := func(from traceCausalProjectionCrossDirectionKey, entry TraceCausalProjectionCrossDirectionOverlap) bool {
		if from.direction == "" {
			return false
		}
		target := traceCausalProjectionCrossDirectionKey{from.subject, entry.LineStart, entry.LineEnd, strings.TrimSpace(entry.Direction)}
		for _, list := range levelEntries[target] {
			for _, back := range list {
				if back.LineStart == from.start && back.LineEnd == from.end &&
					strings.TrimSpace(back.Direction) == from.direction &&
					math.Abs(back.OverlapMS-entry.OverlapMS) <= traceCausalProjectionCrossDirectionPairTolerance {
					return true
				}
			}
		}
		return false
	}
	type foldKey struct {
		env              traceCausalProjectionCrossDirectionEnvelope
		direction, basis string
	}
	type folded struct {
		entry  TraceCausalProjectionCrossDirectionOverlap
		folded bool
	}
	next := map[*TraceCausalProjectionNode][]folded{}
	for _, row := range rows {
		isFolding := folding[row]
		subject := traceCausalProjectionCanonicalNode(row.Subject)
		affected := isFolding
		var kept []TraceCausalProjectionCrossDirectionOverlap
		sums := map[foldKey]float64{}
		var order []foldKey
		accumulated := map[[2]int]bool{} // (level, entry) indexes that entered a sum
		levels := levelsOf(row)
		for li, level := range levels {
			for ei, entry := range level.entries {
				target := traceCausalProjectionCrossDirectionKey{subject, entry.LineStart, entry.LineEnd, strings.TrimSpace(entry.Direction)}
				env, targetOwned := owned[target]
				if !isFolding && !targetOwned {
					continue
				}
				if !reciprocal(level.key, entry) {
					continue
				}
				affected = true
				accumulated[[2]int{li, ei}] = true
				if !targetOwned {
					env = traceCausalProjectionCrossDirectionEnvelope{entry.LineStart, entry.LineEnd}
				}
				key := foldKey{env: env, direction: strings.TrimSpace(entry.Direction), basis: strings.TrimSpace(entry.Basis)}
				if _, seen := sums[key]; !seen {
					order = append(order, key)
				}
				sums[key] += entry.OverlapMS
			}
		}
		if !affected {
			continue
		}
		if isFolding {
			// The merged row keeps, verbatim, the entries it published before
			// the fold that no member pair accounts for (its seed's own).
			for _, entry := range row.CrossDirectionOverlaps {
				inSum := false
				for li, level := range levels {
					for ei, candidate := range level.entries {
						if accumulated[[2]int{li, ei}] && candidate == entry {
							inSum = true
						}
					}
				}
				if !inSum {
					kept = append(kept, entry)
				}
			}
		} else {
			for ei, entry := range row.CrossDirectionOverlaps {
				if !accumulated[[2]int{0, ei}] {
					kept = append(kept, entry)
				}
			}
		}
		list := make([]folded, 0, len(kept)+len(order))
		for _, entry := range kept {
			list = append(list, folded{entry: entry})
		}
		for _, key := range order {
			list = append(list, folded{folded: true, entry: TraceCausalProjectionCrossDirectionOverlap{
				OverlapMS: math.Round(sums[key]*1000) / 1000,
				LineStart: key.env.start, LineEnd: key.env.end,
				Direction: key.direction, Basis: key.basis,
			}})
		}
		sort.SliceStable(list, func(i, j int) bool { return list[i].entry.OverlapMS > list[j].entry.OverlapMS })
		next[row] = list
	}
	if len(next) == 0 {
		return
	}
	// Cuts: a folded pair above the smaller of its two rows' values, and
	// entries beyond the partner cap. A cut pair leaves both rows.
	type pairKey struct {
		subject string
		a, b    traceCausalProjectionCrossDirectionEnvelope
	}
	cutPairs := map[pairKey]bool{}
	pairOf := func(subject string, row *TraceCausalProjectionNode, entry TraceCausalProjectionCrossDirectionOverlap) pairKey {
		a := traceCausalProjectionCrossDirectionEnvelope{row.LineStart, row.LineEnd}
		b := traceCausalProjectionCrossDirectionEnvelope{entry.LineStart, entry.LineEnd}
		if b.start < a.start || (b.start == a.start && b.end < a.end) {
			a, b = b, a
		}
		return pairKey{subject, a, b}
	}
	// Both rows of a folded pair are rebuilt here, each with its folded
	// entry toward the other (a folded entry is reciprocal by construction),
	// so checking every folded entry against its own row's value cuts the
	// pair exactly when it exceeds the smaller of the two.
	for row, list := range next {
		subject := traceCausalProjectionCanonicalNode(row.Subject)
		bound := traceCausalProjectionDisplayValue(*row)
		for _, item := range list {
			if item.folded && item.entry.OverlapMS > bound+traceCausalProjectionCrossDirectionPairTolerance {
				cutPairs[pairOf(subject, row, item.entry)] = true
			}
		}
	}
	// The cap is read against the value cuts only, every row from the same
	// snapshot, so the result never depends on the order the rows are
	// visited in (a cap cut on one row cannot change another row's count).
	capCuts := map[pairKey]bool{}
	for row, list := range next {
		subject := traceCausalProjectionCanonicalNode(row.Subject)
		kept := 0
		for _, item := range list {
			key := pairOf(subject, row, item.entry)
			if cutPairs[key] {
				continue
			}
			kept++
			if kept > TraceCausalProjectionCrossDirectionOverlapCap {
				capCuts[key] = true
			}
		}
	}
	for key := range capCuts {
		cutPairs[key] = true
	}
	for row, list := range next {
		subject := traceCausalProjectionCanonicalNode(row.Subject)
		entries := make([]TraceCausalProjectionCrossDirectionOverlap, 0, len(list))
		omitted := 0
		for _, item := range list {
			if cutPairs[pairOf(subject, row, item.entry)] {
				omitted++
				continue
			}
			entries = append(entries, item.entry)
		}
		if len(entries) == 0 {
			entries = nil
		}
		row.CrossDirectionOverlaps = entries
		row.CrossDirectionOverlapsOmitted += omitted
	}
}

// TraceCausalProjectionCrossDirectionPairOverlap is the one reading of the
// overlap a row pair states, for the reader's mutual sentences and the
// model's relation roster alike: the sum of the row's entries that point at
// the partner's exact line envelope (with the partner's fix direction when
// the partner publishes one), one entry per distinct (value, basis), and it
// is the pair's figure only when the partner states the same sum back toward
// the row within the engine's printed precision. Entries of different support
// bases are parts of one pair (the presentation merge keeps them apart,
// R-378-5 §C Q6). ok=false when either side states nothing toward the other
// or the two sums differ — two partner rows on one envelope (twins) or a
// one-sided entry; the faces then keep their per-entry reading.
func TraceCausalProjectionCrossDirectionPairOverlap(row, partner TraceCausalProjectionNode) (float64, bool) {
	forward, forwardOK := traceCausalProjectionCrossDirectionSumToward(row, partner)
	back, backOK := traceCausalProjectionCrossDirectionSumToward(partner, row)
	if !forwardOK || !backOK || math.Abs(forward-back) > traceCausalProjectionCrossDirectionPairTolerance {
		return 0, false
	}
	return forward, true
}

func traceCausalProjectionCrossDirectionSumToward(from, to TraceCausalProjectionNode) (float64, bool) {
	direction := strings.TrimSpace(to.FixDirection)
	type part struct {
		ms    float64
		basis string
	}
	seen := map[part]bool{}
	total := 0.0
	for _, entry := range from.CrossDirectionOverlaps {
		if entry.OverlapMS <= 0 || entry.LineStart != to.LineStart || entry.LineEnd != to.LineEnd {
			continue
		}
		if direction != "" && strings.TrimSpace(entry.Direction) != direction {
			continue
		}
		key := part{entry.OverlapMS, strings.TrimSpace(entry.Basis)}
		if seen[key] {
			continue
		}
		seen[key] = true
		total += entry.OverlapMS
	}
	if len(seen) == 0 {
		return 0, false
	}
	return math.Round(total*1000) / 1000, true
}
