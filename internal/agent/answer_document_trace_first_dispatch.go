package agent

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Enrich an existing selected wake role, never mint a role or change its
// rank. Replacing repeated opaque scope IDs with an explicit local alias pays
// for the exact operands: the rendered section cannot grow. Single-seat
// scopes and views without independent physical witnesses stay untouched.
func traceFirstDispatchRecap(ledger types.ObservationLedger, roles []types.TraceWakeupEdgeRoleAuthority) (string, map[string]string, map[string]string) {
	if len(roles) < 2 {
		return "", nil, nil
	}
	type group struct {
		path, query, payload string
		waker, wakee         types.RuntimeWakeupThread
	}
	type fact struct {
		group group
		at    float64
		line  int
		d     types.TraceWakeupFirstDispatch
	}
	type point struct {
		path, query, payload string
		line                 int
	}
	byID := map[string]fact{}
	points := map[point]fact{}
	disputed := map[point]bool{}
	disputedID := map[string]bool{}
	pointOf := func(f fact) point { g := f.group; return point{g.path, g.query, g.payload, f.line} }
	for _, r := range ledger.Records {
		if r.Predicate != "wakeup_chain_edge" {
			continue
		}
		d, e, ok := types.DecodeTraceWakeupFirstDispatch(r)
		if !ok {
			continue
		}
		ref := r.SourceRef
		f := fact{group{ref.Path, ref.QueryScopeID, ref.PayloadRef, e.Waker, e.Wakee}, e.Timestamp, e.Line, d}
		k := pointOf(f)
		// Branch coordinates are not a new physical dispatch. Compare the
		// measured operands, not the credential hash of the branch receipt.
		if prior, seen := points[k]; seen && (prior.group != f.group || prior.at != f.at || prior.d.Timestamp != d.Timestamp || prior.d.Line != d.Line || prior.d.CPU != d.CPU) {
			disputed[k] = true
		}
		points[k] = f
		if prior, seen := byID[r.ID]; seen && prior != f {
			disputedID[r.ID] = true
			disputed[k], disputed[pointOf(prior)] = true, true
		}
		byID[r.ID] = f
	}
	if len(points) == 0 {
		return "", nil, nil
	}
	factsByGroup := map[group][]fact{}
	for k, f := range points {
		if !disputed[k] {
			factsByGroup[f.group] = append(factsByGroup[f.group], f)
		}
	}
	for _, fs := range factsByGroup {
		sort.Slice(fs, func(i, j int) bool { return fs[i].line < fs[j].line })
	}
	selected := map[point]bool{}
	scopeRows := map[string]int{}
	for _, r := range roles {
		scopeRows[r.Scope]++
		if f, ok := byID[r.SourceRecordID]; ok && !disputedID[r.SourceRecordID] &&
			r.Waker == types.RuntimeWakeupThreadLabel(f.group.waker) && r.Wakee == types.RuntimeWakeupThreadLabel(f.group.wakee) {
			selected[pointOf(f)] = true
		}
	}
	aliases, suffix := map[string]string{}, map[string]string{}
	var head strings.Builder
	seenGroup := map[group]bool{}
	seats := len(roles)
	for _, owner := range roles {
		scope := owner.Scope
		if scopeRows[scope] < 2 || aliases[scope] != "" {
			continue
		}
		alias := fmt.Sprintf("W%d", len(aliases)+1)
		decl := fmt.Sprintf("- wakeup scope alias: %s = `%s`\n", alias, scope)
		budget := scopeRows[scope]*(len(scope)-len(alias)) - len(decl)
		before := seats
		// First carry two independently proven examples for an
		// already selected endpoint pair; then use any spare bytes for the
		// other selected wakes. This is a display sample, not a census.
		for _, repeat := range []bool{true, false} {
			for _, r := range roles {
				f, ok := byID[r.SourceRecordID]
				if !ok || r.Scope != scope || disputedID[r.SourceRecordID] || !selected[pointOf(f)] || disputed[pointOf(f)] || suffix[r.SourceRecordID] != "" || seats == 0 {
					continue
				}
				var other *fact
				if !seenGroup[f.group] {
					for _, peer := range factsByGroup[f.group] {
						if !selected[pointOf(peer)] {
							p := peer
							other = &p
							break
						}
					}
				}
				if repeat && other == nil {
					continue
				}
				format := func(x fact) string {
					ts := func(t float64) string { return strconv.FormatFloat(t, 'f', -1, 64) }
					return fmt.Sprintf("L%d@%s→L%d@%s/CPU%d/%.3fms", x.line, ts(x.at), x.d.Line, ts(x.d.Timestamp), x.d.CPU, (x.d.Timestamp-x.at)*1000)
				}
				line := "; first_dispatch (wake→run/CPU/ready)=" + format(f)
				n := 1
				if repeat {
					line += "; separate_wake (dispatch only; no inherited sleep/priority)=" + format(*other)
					n++
				}
				if len(line) > budget || n > seats {
					continue
				}
				suffix[r.SourceRecordID] = line
				seats -= n
				budget -= len(line)
				seenGroup[f.group] = true
			}
		}
		if seats < before {
			aliases[scope] = alias
			head.WriteString(decl)
		} else {
			scopeRows[scope] = 0
		}
	}
	return head.String(), aliases, suffix
}
