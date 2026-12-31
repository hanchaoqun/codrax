package agent

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Keys refer to offered selectors in one dispatch, not every witnessing
// call. Presence means selected; true requires the exact bound table, all
// retained rows and all notes to have been supplied in this same request.
type investigationOfferedView struct {
	observation string
	view        types.RuntimeMeasurementView
}

type investigationViewPublications map[investigationOfferedView]bool

const investigationIndexLimits = "Check cited metric, phase, group; a difference of counts alone does not identify excluded members. Opinions cannot prove or rule out states or causes."

func unaddressedInvestigationUnits(units []types.InvestigationInterpretationUnit) bool {
	return len(units) >= 2 && !slices.ContainsFunc(units, func(u types.InvestigationInterpretationUnit) bool {
		return len(u.NativeRefs) != 0
	})
}

// An alternative to dropping whole units when their rows, rulers and notes
// were already supplied in this request. It is all-or-nothing: only intern
// the exact offered selectors. Do not spend any unused header space on prose.
func investigationPublishedRowIndex(h *types.InvestigationNativeFactHandoff, contexts map[int][]investigationNativeReferenceContext, facts boundedInvestigationFactSources, twins map[string]string, published investigationViewPublications, headerBudget, bodyBudget int) (string, string, bool) {
	set := bindPublishedInvestigationRows(h, contexts, facts, twins, published)
	ordinals := make([]int, len(set.units))
	for i := range ordinals {
		ordinals[i] = i
	}
	return set.encode(ordinals, headerBudget, bodyBudget)
}

// Validate the entire handoff before considering any subset. Missing
// publication is never equivalent to omitting a finding for space.
type publishedInvestigationRows struct {
	units    []types.InvestigationInterpretationUnit
	contexts map[int][]investigationNativeReferenceContext
	bounded  bool // request scope only; raw measurements do not acquire fact authority
}

func bindPublishedInvestigationRows(h *types.InvestigationNativeFactHandoff, contexts map[int][]investigationNativeReferenceContext, facts boundedInvestigationFactSources, twins map[string]string, published investigationViewPublications) publishedInvestigationRows {
	set := publishedInvestigationRows{contexts: contexts, bounded: facts != nil && h.InterpretationRole == types.InvestigationIndependentAnalysis}
	for i, unit := range h.InterpretationUnits {
		if !unit.Valid() || facts.wholeViewOnly(unit) || len(contexts[i]) != len(unit.NativeRefs) {
			return publishedInvestigationRows{}
		}
		u := investigationUnitWithOfferedSelectors(unit, twins)
		for j, r := range u.NativeRefs {
			c := contexts[i][j]
			if !published[investigationOfferedView{r.ObservationID, r.View}] ||
				!c.requireCitedRows || c.UseLimit == "" || len(c.Rows) != len(r.RowIndices) {
				return publishedInvestigationRows{}
			}
		}
		set.units = append(set.units, u)
	}
	return set
}

// First keep every finding the expanded preview delivered. Try adding whole
// findings in the same priority order (addressed first), always emitting
// original ordinals. Count absent expanded units, not compression savings.
func extendInvestigationPreview(p investigationInterpretationPreview, h *types.InvestigationNativeFactHandoff, contexts map[int][]investigationNativeReferenceContext, facts boundedInvestigationFactSources, twins map[string]string, published investigationViewPublications, headerBudget, bodyBudget int) (string, investigationInterpretationPreview) {
	n := len(h.InterpretationUnits)
	// nil is outside bounded-fact scope. A non-nil empty set may still
	// have current raw rows, but cannot authorize general fact compaction.
	if n < 2 || len(p.unitBytes) != n || facts == nil || p.sanitized || h.InterpretationRole != types.InvestigationIndependentAnalysis {
		return "", p
	}
	set := bindPublishedInvestigationRows(h, contexts, facts, twins, published)
	// Longer lists of source indices must fit within the original allowance
	// for the heading and the partial disclosure, never at prose's expense.
	overhead := headerBudget + len(investigationOmissionNotice("declared units", n, p.shown, p.totalBytes-p.publishedBytes))
	ordinals := slices.Clone(p.shown)
	slices.Sort(ordinals)
	plan := set.rowCitationPlan()
	// Once the compact index borrows rows from this request, every entry
	// point into a local family needs the same disclosure and budget.
	// Keep the expanded preview's original findings as the fallback.
	var bundles [][]int
	if len(facts) == 0 {
		bundles = slices.Concat(plan.partitions, plan.sparse)
	}
	citesSubset := func(i int) bool {
		return len(facts) == 0 && slices.ContainsFunc(plan.sparse, func(group []int) bool { return slices.Contains(group, i) })
	}
	omitted := p.totalBytes
	for _, i := range ordinals {
		omitted -= p.unitBytes[i]
	}
	var header string
	try := func(reuseGroups bool, add ...int) {
		if len(bundles) > 0 {
			var linked []int
			for _, i := range slices.Concat(ordinals, add) {
				linked = append(linked, linkedInvestigationUnits(i, bundles)...)
			}
			add = linked
		}
		next, remaining := slices.Clone(ordinals), omitted
		for _, i := range add {
			if at, present := slices.BinarySearch(next, i); !present {
				next = slices.Insert(next, at, i)
				remaining -= p.unitBytes[i]
			}
		}
		if len(next) == len(ordinals) {
			return
		}
		var notice string
		if slices.ContainsFunc(next, citesSubset) {
			// Publication of the whole table licenses a lookup, not a
			// table-wide claim. Charge the scope warning and omission list
			// to the existing header/disclosure allowance, never to prose.
			notice = set.subsetNotice(next, remaining)
		} else if len(next) < n {
			notice = "\n" + investigationOmissionNotice("declared units", n, next, remaining)
		}
		lead, body, ok := set.encodeRows(next, min(headerBudget, overhead-len(notice)), bodyBudget, reuseGroups)
		if ok {
			header, ordinals = lead, next
			omitted = remaining
			p.shown, p.text, p.publishedBytes, p.contextOmittedUnits = ordinals, body+notice, len(body), 0
			p.partial = len(next) < n
		}
	}
	// Every proposal includes the denominator and keeps all earlier
	// findings. No subset can stand in for the whole.
	for _, group := range plan.proposals {
		try(false, group...)
	}
	if len(facts) == 0 {
		for _, group := range plan.sparse {
			try(false, group...)
		}
		return header, p
	}
	for _, addressed := range []bool{true, false} {
		for i, unit := range set.units {
			if addressed != (len(unit.NativeRefs) > 0) || len(unit.Text) > bodyBudget {
				continue
			}
			try(false, i)
		}
	}
	// Only extend the successful selection. Favor new published rows over
	// another explanation of the same operands, never inspecting the prose.
	// Stable ties and final output both follow original source order.
	if len(set.units) == n && len(ordinals) < n {
		for _, i := range set.additionalRowOrder(ordinals, bodyBudget) {
			try(true, i)
		}
	}
	// A successful extension can still leave only isolated summaries.
	// Compete once from scratch, never trading whole or addressed units
	// for wider coverage. The caller validated freshness; binding above
	// requires every cited view and its notes in the same dispatch.
	if len(set.units) != n || p.sanitized || len(ordinals) == 0 || len(ordinals) == n {
		return header, p
	}
	current := set.coverage(ordinals)
	if current.grouped {
		return header, p
	}
	original, incumbent := p, header
	header, ordinals, omitted = "", nil, p.totalBytes
	for _, i := range set.additionalRowOrder(nil, bodyBudget) {
		try(true, i)
	}
	candidate := set.coverage(ordinals)
	if !candidate.improves(current) {
		return incumbent, original
	}
	// Re-key scope labels to the new dictionary. As with the citation
	// legend, spend only pooled navigation slack, never more prose.
	spare := headerBudget - len(header) + bodyBudget - p.publishedBytes
	labels := set.scopeLegend(ordinals, set.sources(ordinals), headerBudget+bodyBudget)
	if labels != "" {
		if investigationCitationLegend(contexts, ordinals, spare-len(labels)) == "" {
			return incumbent, original
		}
		header = investigationIndexHeading + labels + header[len(investigationIndexHeading):]
	}
	return header, p
}

// Keep separate rulers for co-cited rows. A second view's complete
// population (or its later endpoint) says nothing about the first one's.
func (set publishedInvestigationRows) subsetNotice(shown []int, omitted int) string {
	var rows strings.Builder
	var missing []int
	for i, unit := range set.units {
		if _, found := slices.BinarySearch(shown, i); !found {
			missing = append(missing, i)
			continue
		}
		for j, ref := range unit.NativeRefs {
			fmt.Fprintf(&rows, " %d.%d=%d/%d", i, j, len(ref.RowIndices), set.contexts[i][j].retainedRowCount)
		}
	}
	notice := "\n"
	if len(missing) > 0 {
		notice += investigationOmissionStatus("declared units", len(set.units), shown, omitted) +
			" Check original native_fact_handoff for omitted limitations.\n"
	}
	return notice + fmt.Sprintf("Cited/retained rows by unit.ref:%s; omitted indices %v. Each operand keeps its own view and local cutoff. Nested rows are not additive.\n", rows.String(), missing)
}

type investigationPublishedRow struct {
	investigationOfferedView
	index int
}

type investigationCitationPlan struct {
	partitions [][]int // exact disjoint covers, even if the view wasn't published
	proposals  [][]int // requires complete publication
	sparse     [][]int // disjoint or explicitly anchored local rows; not a partition
}

func linkedInvestigationUnits(i int, bundles [][]int) []int {
	indices := []int{i}
	for n := 0; n < len(indices); n++ {
		for _, bundle := range bundles {
			if !slices.Contains(bundle, indices[n]) {
				continue
			}
			for _, member := range bundle {
				if !slices.Contains(indices, member) {
					indices = append(indices, member)
				}
			}
		}
	}
	return indices
}

// A small table can be cited whole with separate findings about subsets.
// Oversized tables still need a disjoint partition. Never manufacture a
// denominator from the largest citation or merge overlapping references.
func (set publishedInvestigationRows) rowCitationPlan() investigationCitationPlan {
	var plan investigationCitationPlan
	type detail struct {
		unit int
		rows []int
	}
	type citationSet struct {
		size        int
		rows        map[int]bool
		units       []int
		invalid     bool
		overlap     bool
		unpublished bool
		source      string
		whole       []int
		parts       []detail
	}
	byView := map[investigationOfferedView]*citationSet{}
	partitioned := make([]bool, len(set.units))
	var order []*citationSet
	for i, unit := range set.units {
		if len(unit.NativeRefs) != len(set.contexts[i]) {
			return investigationCitationPlan{}
		}
		for j, ref := range unit.NativeRefs {
			c := set.contexts[i][j]
			if c.retainedRowCount > types.MaxInvestigationNativeRowIndices {
				partitioned[i] = true
			}
			key := investigationOfferedView{ref.ObservationID, ref.View}
			p := byView[key]
			if p == nil {
				p = &citationSet{source: ref.ObservationID, size: c.retainedRowCount, rows: make(map[int]bool)}
				byView[key] = p
				order = append(order, p)
			}
			p.unpublished = p.unpublished || !c.publishedInRequest
			if c.retainedRowCount != p.size {
				p.invalid = true
				continue
			}
			p.units = append(p.units, i)
			// Unit.Valid already checked uniqueness within each reference.
			if len(ref.RowIndices) == p.size {
				p.whole = append(p.whole, i)
			} else {
				p.parts = append(p.parts, detail{i, ref.RowIndices})
			}
			for _, r := range ref.RowIndices {
				p.overlap = p.overlap || p.rows[r]
				if r < 0 || r >= p.size || p.size > types.MaxInvestigationNativeRowIndices && p.rows[r] {
					p.invalid = true
				}
				p.rows[r] = true
			}
		}
	}
	fragmented := func(primary *citationSet, i int) bool {
		for j, ref := range set.units[i].NativeRefs {
			other := byView[investigationOfferedView{ref.ObservationID, ref.View}]
			if len(set.contexts[i][j].RowGroups) > 0 || other.invalid || other.unpublished ||
				(other != primary && len(ref.RowIndices) != other.size) {
				return true
			}
		}
		return false
	}
	// A finding can cite a local set alongside that same observation's
	// complete summary, then discuss distinct subsets in separate units.
	// The parent must itself cite every referenced row, not just as many
	// rows as its children add up to. Within-reference uniqueness and range
	// have already been checked, so equality with the union size proves
	// containment. This never infers a whole table from a partial citation.
	anchoredSubsets := func(p *citationSet) bool {
		summary := byView[investigationOfferedView{p.source, types.RuntimeMeasurementSummary}]
		if summary == nil || summary == p || summary.invalid || summary.unpublished {
			return false
		}
		parent := false
		children := make(map[int]bool)
		for i, part := range p.parts {
			if i > 0 && part.unit == p.parts[i-1].unit {
				return false // aliases of one unit are not independent findings
			}
			if len(part.rows) == len(p.rows) {
				if parent || !slices.Contains(summary.whole, part.unit) {
					return false
				}
				parent = true
				continue
			}
			for _, row := range part.rows {
				if children[row] {
					return false
				}
				children[row] = true
			}
		}
		return parent && len(children) != 0
	}
	var result, fallback [][]int
	for _, p := range order {
		if p.invalid || len(p.units) < 2 {
			continue
		}
		// A bounded raw query may cite only exceptions. Keep all distinct
		// citations to this view together, including their other operands.
		// Never promote a fragment of another table/partition via this one.
		if len(p.rows) != p.size {
			if !p.unpublished && p.size <= types.MaxInvestigationNativeRowIndices &&
				(!p.overlap || anchoredSubsets(p)) &&
				!slices.ContainsFunc(p.units, func(i int) bool { return fragmented(p, i) }) {
				plan.sparse = append(plan.sparse, p.units)
			}
			continue
		}
		if p.size > types.MaxInvestigationNativeRowIndices {
			plan.partitions = append(plan.partitions, p.units)
			if p.unpublished {
				continue
			}
			result = append(result, p.units)
			// Large raw rosters can displace their own expanded summary.
			// After the complete parts, try each whole summary in order.
			summary := byView[investigationOfferedView{p.source, types.RuntimeMeasurementSummary}]
			if summary != nil && !summary.invalid && !summary.unpublished {
				for _, i := range summary.whole {
					fallback = append(fallback, slices.Concat(p.units, []int{i}))
				}
			}
			continue
		}
		if p.unpublished || len(p.whole) == 0 || len(p.parts) == 0 {
			continue
		}
		result = append(result, p.units)
		// Try every complete group first. If details compete for space,
		// keep all table-wide findings and prefer more distinct cited rows
		// in this view (source order for ties). Never import one fragment
		// of an oversized table through a second, smaller view.
		if len(p.parts) > 1 && !slices.ContainsFunc(p.units, func(i int) bool { return partitioned[i] }) {
			slices.SortStableFunc(p.parts, func(a, b detail) int { return len(b.rows) - len(a.rows) })
			for _, part := range p.parts {
				fallback = append(fallback, slices.Concat(p.whole, []int{part.unit}))
			}
		}
	}
	plan.proposals = append(result, fallback...)
	return plan
}

type investigationRowCoverage struct {
	rows      map[investigationPublishedRow]bool
	whole     int
	addressed int
	grouped   bool
}

func (candidate investigationRowCoverage) improves(current investigationRowCoverage) bool {
	return candidate.grouped && candidate.whole >= current.whole &&
		candidate.addressed >= current.addressed && len(candidate.rows) > len(current.rows)
}

func (set publishedInvestigationRows) coverage(shown []int) investigationRowCoverage {
	result := investigationRowCoverage{whole: len(shown), rows: make(map[investigationPublishedRow]bool)}
	for _, i := range shown {
		if len(set.units[i].NativeRefs) > 0 {
			result.addressed++
		}
		for j, r := range set.units[i].NativeRefs {
			c := set.contexts[i][j]
			result.grouped = result.grouped || c.publishedInRequest && len(c.RowGroups) != 0
			for _, index := range r.RowIndices {
				result.rows[investigationPublishedRow{investigationOfferedView{r.ObservationID, r.View}, index}] = true
			}
		}
	}
	return result
}

func (set publishedInvestigationRows) additionalRowOrder(shown []int, budget int) []int {
	seen := set.coverage(shown)
	grouped := seen.grouped
	var order []int
	coverage := make([]int, len(set.units))
	for i, u := range set.units {
		if _, present := slices.BinarySearch(shown, i); present || len(u.Text) > budget {
			continue
		}
		more := set.coverage([]int{i})
		grouped = grouped || more.grouped
		for key := range more.rows {
			if !seen.rows[key] {
				coverage[i]++
			}
		}
		if len(u.NativeRefs) == 0 {
			coverage[i] = -1 // addressed findings first, as above
		}
		order = append(order, i)
	}
	if !grouped {
		return nil
	}
	slices.SortStableFunc(order, func(i, j int) int { return coverage[j] - coverage[i] })
	return order
}

func (set publishedInvestigationRows) encode(ordinals []int, headerBudget, bodyBudget int) (string, string, bool) {
	return set.encodeRows(ordinals, headerBudget, bodyBudget, false)
}

func (set publishedInvestigationRows) sources(ordinals []int) []string {
	var sources []string
	for _, i := range ordinals {
		for _, r := range set.units[i].NativeRefs {
			if !slices.Contains(sources, r.ObservationID) {
				sources = append(sources, r.ObservationID)
			}
		}
	}
	return sources
}

func (set publishedInvestigationRows) encodeRows(ordinals []int, headerBudget, bodyBudget int, reuseGroups bool) (string, string, bool) {
	sources := set.sources(ordinals)
	var units [][]any
	var addresses [][][]any
	var offered []types.InvestigationInterpretationUnit
	reused := false
	for _, i := range ordinals {
		u := set.units[i]
		refs := [][]any{}
		for j, r := range u.NativeRefs {
			c := set.contexts[i][j]
			index := slices.Index(sources, r.ObservationID)
			ref := []any{index, r.View, r.RowIndices}
			if reuseGroups && len(c.RowGroups) > 0 {
				// The exact table already supplies the group columns and
				// values. Keep each cited row's role in citation order, not
				// a split at the original table's detail count.
				if !c.publishedInRequest || len(r.RowIndices) != len(c.RowGroups) {
					return "", "", false
				}
				roles := make([]string, len(c.RowGroups))
				for k, g := range c.RowGroups {
					roles[k] = g.Role
				}
				group := map[string]any{"row_roles": roles}
				if len(c.ParentGroup) > 0 {
					group["parent_group"] = c.ParentGroup
				}
				ref = append(ref, group)
				reused = true
			} else if len(c.ParentGroup) != 0 || len(c.RowGroups) != 0 {
				ref = append(ref, c.investigationGroupOwnership)
			}
			refs = append(refs, ref)
		}
		units = append(units, investigationIndexedUnit(i, refs, u))
		addresses = append(addresses, refs)
		offered = append(offered, u)
	}
	if reuseGroups {
		if !reused {
			return "", "", false
		}
		ids, _ := json.Marshal(sources)
		return investigationIndexWithBodyLimits(ids, units, headerBudget, bodyBudget)
	}
	if len(sources) == 0 {
		// Only share the schema, not the reference status: every entry
		// retains its own explicit empty refs array and original ordinal.
		// A subset of an addressed handoff must not acquire this lane.
		if len(units) == 0 || !unaddressedInvestigationUnits(set.units) {
			return "", "", false
		}
		const header = "## Independent Investigation Interpretation\n\nAdvisory only. [unit, [], text, boundaries?, unverified support_refs?]. Each [] in the second field means native_reference_status=no_native_row_address. Keep each finding with its boundaries. Use native rows and limits for prose, tables and diagrams. Check each operand's group, scope and unit; a difference of counts alone does not identify excluded members. Opinions cannot prove or rule out a state, relation or cause.\n\n"
		body, err := json.Marshal(units)
		if err != nil || len(header) > headerBudget || len(body) > bodyBudget {
			return "", "", false
		}
		return header, string(body), true
	}
	ids, _ := json.Marshal(sources)
	const inline = "[unit, refs, text, boundaries?, unverified support_refs?]. Refs"
	if header, body, ok := investigationInlineIndex(inline, ids, units, headerBudget, bodyBudget); ok {
		// Labels are navigation only. Spend spare header bytes after fitting
		// all addresses and findings, never move the ID dictionary for them.
		if legend := set.scopeLegend(ordinals, sources, headerBudget-len(header)); legend != "" {
			header = investigationIndexHeading + legend + header[len(investigationIndexHeading):]
		}
		header, body = set.withSharedRowLimit(ordinals, header, body, headerBudget, bodyBudget)
		return header, body, true
	}

	// Keep the same validated coordinates, including group ownership. If
	// inline references do not fit, transpose only the navigation into
	// the header. Both arrays are total and aligned by original ordinal.
	if header, body, ok := investigationColumnarIndex(offered, ids, addresses, ordinals, headerBudget, bodyBudget); ok {
		return header, body, true
	}
	if header, body, ok := investigationSharedAddressIndex(offered, ids, addresses, ordinals, headerBudget, bodyBudget); ok || !set.bounded {
		return header, body, ok
	}
	// The heading can fit the source dictionary but not both the dictionary
	// and the limits. Move only the latter to the body, not a single byte of
	// the findings to the heading. Keep all original row and group addresses.
	return investigationIndexWithBodyLimits(ids, units, headerBudget, bodyBudget)
}

const investigationIndexHeading = "## Independent Investigation Interpretation\n\n"

func investigationIndexWithBodyLimits(ids []byte, units [][]any, headerBudget, bodyBudget int) (string, string, bool) {
	const header = investigationIndexHeading + "Advisory [unit,refs,text,boundaries?,unverified support_refs?]. Refs [source,view,rows,group?] index supplied tables (zero-based); [] unaddressed. observation_ids="
	entries := map[string]any{"limits": investigationIndexLimits, "units": units}
	return investigationIndexPayload(header, ids, entries, headerBudget, bodyBudget)
}

// This is optional guidance from the exact cited publications. It can
// consume spare space only after the index fits. Never displace a finding,
// move a limitation away from its unit, or share a rule across scopes.
func (set publishedInvestigationRows) withSharedRowLimit(ordinals []int, header, body string, headerBudget, bodyBudget int) (string, string) {
	var basis investigationNativeReferenceLimitBasis
	var refs int
	for _, i := range ordinals {
		contexts := set.contexts[i]
		if len(contexts) == 0 || len(contexts) != len(set.units[i].NativeRefs) {
			return header, body
		}
		for _, c := range contexts {
			current := investigationNativeReferenceLimitBasis{c.QueryWindow, c.QuerySelection, c.ThreadTID, c.UseLimit}
			if !c.publishedInRequest || c.UseLimit == "" || refs > 0 && current != basis {
				return header, body
			}
			basis = current
			refs++
		}
	}
	if refs < 2 {
		return header, body
	}
	encoded, err := json.Marshal(basis.UseLimit)
	if err != nil {
		return header, body
	}
	line := "All cited rows: use_limit=" + string(encoded) + "\n"
	intro := investigationIndexHeading + line
	tail := header[len(investigationIndexHeading):]
	if len(intro)+len(tail) <= headerBudget {
		return intro + tail, body
	}
	if len(intro) <= headerBudget && len(tail)+len(body) <= bodyBudget {
		return intro, tail + body
	}
	return header, body
}

// Scope is often in the native table label (e.g. starts vs completions),
// not in its numeric rows. Key by the offered source ordinal, not the
// original selector order. Never infer a label from a sibling view.
func (set publishedInvestigationRows) scopeLegend(ordinals []int, sources []string, spare int) string {
	const prefix = "scope_by_source="
	if len(sources) < 2 || spare <= len(prefix) {
		return ""
	}
	labels := make(map[int]string)
	for _, i := range ordinals {
		for j, ref := range set.units[i].NativeRefs {
			c := set.contexts[i][j]
			if !c.publishedInRequest {
				return ""
			}
			if len(c.ParentGroup) != 0 || len(c.RowGroups) != 0 {
				continue // the address already carries its group
			}
			index := slices.Index(sources, ref.ObservationID)
			if prev, found := labels[index]; index < 0 || c.Label == "" || (found && prev != c.Label) {
				return ""
			}
			labels[index] = c.Label
		}
	}
	if len(labels) < 2 {
		return ""
	}
	raw, err := json.Marshal(labels)
	if err != nil || len(prefix)+len(raw)+1 > spare {
		return ""
	}
	return prefix + string(raw) + "\n"
}

func investigationInlineIndex(schema string, ids []byte, entries any, headerBudget, bodyBudget int) (string, string, bool) {
	header := investigationIndexHeading + "Advisory. " + schema + " [source,view,rows,group?] zero-based; [] unaddressed. " + investigationIndexLimits + " observation_ids="
	return investigationIndexPayload(header, ids, entries, headerBudget, bodyBudget)
}

func investigationIndexPayload(header string, ids []byte, entries any, headerBudget, bodyBudget int) (string, string, bool) {
	encoded, err := json.Marshal(entries)
	body := string(encoded)
	dictionary := string(ids) + "\n\n"
	// A long ID list can share the body allowance, never the reverse.
	if len(header)+len(dictionary) <= headerBudget {
		header += dictionary
	} else {
		body = dictionary + body
	}
	if err != nil || len(header) > headerBudget || len(body) > bodyBudget {
		return "", "", false
	}
	return header, body, true
}

func investigationIndexedUnit(i int, refs any, u types.InvestigationInterpretationUnit) []any {
	entry := []any{i, refs, u.Text}
	if len(u.Boundaries) > 0 || len(u.SupportRefs) > 0 {
		entry = append(entry, u.Boundaries, u.SupportRefs)
	}
	return entry
}

// Several findings may cite the same operands in different orders. Intern
// only the complete, already validated address (including row order and
// group ownership) within this request. Never share text or support refs.
func investigationSharedAddressIndex(units []types.InvestigationInterpretationUnit, ids []byte, addresses [][][]any, ordinals []int, headerBudget, bodyBudget int) (string, string, bool) {
	if len(units) < 2 || len(units) != len(addresses) {
		return "", "", false
	}
	var refs []json.RawMessage
	seen := make(map[string]int)
	entries := make([][]any, len(units))
	repeated := false
	for i, unit := range units {
		indices := make([]int, len(addresses[i]))
		for j, address := range addresses[i] {
			key, err := json.Marshal(address)
			if err != nil {
				return "", "", false
			}
			index, found := seen[string(key)]
			if !found {
				index = len(refs)
				refs = append(refs, key)
				seen[string(key)] = index
			} else {
				repeated = true
			}
			indices[j] = index
		}
		entries[i] = investigationIndexedUnit(ordinals[i], indices, unit)
	}
	if !repeated {
		return "", "", false
	}
	const shared = "units: [unit, zero-based indices into refs, text, boundaries?, unverified support_refs?]. refs:"
	return investigationInlineIndex(shared, ids, map[string]any{"refs": refs, "units": entries}, headerBudget, bodyBudget)
}

func investigationColumnarIndex(units []types.InvestigationInterpretationUnit, ids []byte, addresses [][][]any, ordinals []int, headerBudget, bodyBudget int) (string, string, bool) {
	refs, err := json.Marshal(addresses)
	var order string
	if len(ordinals) > 0 && ordinals[len(ordinals)-1] != len(ordinals)-1 {
		indices, _ := json.Marshal(ordinals)
		order = "source_indices=" + string(indices) + "\n"
	}
	header := "## Independent Investigation Interpretation\n\nAdvisory [text, unverified support_refs, boundaries?] in unit_refs order. [source,view,rows,group?] zero-based; [] unaddressed. Table limits apply. No proof of claims or causes.\n" + order + "observation_ids=" + string(ids) + "\nunit_refs=" + string(refs) + "\n\n"
	if err != nil || len(header) > headerBudget || len(addresses) != len(units) {
		return "", "", false
	}
	content := make([][]any, len(units))
	for i, u := range units {
		content[i] = []any{u.Text, u.SupportRefs}
		if len(u.Boundaries) > 0 {
			content[i] = append(content[i], u.Boundaries)
		}
	}
	body, err := json.Marshal(content)
	if err != nil || len(body) > bodyBudget {
		return "", "", false
	}
	return header, string(body), true
}
