package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// A display-body key is not a preview/publication identity. The independent
// selectors and their full query receipts remain published beside the body.
// Keep all retained rows, units, notes and population metadata, not only the
// small preview that happens to fit. Scope, target and physical generation
// must also agree. No query authority is derived from equal display bytes.
func runtimeMeasurementContentKey(source, predicate string, p types.RuntimeMeasurementPublication, table types.RuntimeMeasurementTable) string {
	return runtimeMeasurementDisplayBodyKey(source, predicate, p, table, false)
}

// This second display key shares only data storage. Complete notes still
// belong to the strict content key, and every selector keeps its own receipt.
// In particular, equal rows do not equate different query scopes or units.
// (§391 T2: a repeated publication of one typed window-table identity is one
// scope and is not offered or listed twice. The witnesses are still counted
// here as before, so the table keeps this form — its complete note list —
// with only the first witness's selector written.)
func runtimeMeasurementDataKey(source, predicate string, p types.RuntimeMeasurementPublication, table types.RuntimeMeasurementTable) string {
	return runtimeMeasurementDisplayBodyKey(source, predicate, p, table, true)
}

func runtimeMeasurementDisplayBodyKey(source, predicate string, p types.RuntimeMeasurementPublication, table types.RuntimeMeasurementTable, dataOnly bool) string {
	if source == "" || !types.RuntimeMeasurementPredicateIsRegistered(predicate) || !table.IsValid() || table.ObservationID != p.ObservationID || table.HasNativeSamplingFacts() || table.EventData != nil {
		return ""
	}
	copy := table.Clone()
	copy.ObservationID = ""
	if dataOnly {
		copy.Notes = nil
		copy.SharedQueryNotes = nil
		copy.RowNoteKeys = nil
		copy.RowDetailOffsets, copy.RowDetailKey, copy.SharedRowDetailBytes = nil, "", nil
		copy.RowDetailCoreBytes = nil
	}
	if copy.DisplayPopulation != nil {
		if copy.DisplayPopulation.QueryScopeID != p.Source.QueryScopeID {
			return ""
		}
		copy.DisplayPopulation.QueryScopeID = ""
	}
	scope := p.Source
	scope.QueryScopeID, scope.RawRef, scope.PayloadRef = "", "", ""
	raw, err := json.Marshal([]any{source, predicate, p.Version, scope, copy})
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(raw)
	if dataOnly {
		return "measurement-data:" + hex.EncodeToString(digest[:])
	}
	return "measurement-content:" + hex.EncodeToString(digest[:])
}

type runtimeMeasurementContentWitness struct {
	key     string
	dataKey string
	query   string
}

func (w runtimeMeasurementContentWitness) budgetKey() string {
	if w.dataKey != "" {
		return w.dataKey
	}
	return w.key
}

// Only the current private native source and the exact unmodified contract
// table can publish a body. Restored JSON, memo, stale generations, conflicting
// selectors and request-local projections cannot borrow this route.
func runtimeMeasurementContentWitnesses(ctx *types.AgentContext, tables []types.RuntimeMeasurementTable, previewKeys []string) []runtimeMeasurementContentWitness {
	out, _ := runtimeMeasurementContentWitnessesWithSources(ctx, tables, previewKeys)
	return out
}

// runtimeMeasurementContentWitnessesWithSources is runtimeMeasurementContentWitnesses
// with a map from each witness's query receipt (its encoded source) to the
// typed source it encodes, for a writer that spells the receipt with the
// answer request's identity table.
func runtimeMeasurementContentWitnessesWithSources(ctx *types.AgentContext, tables []types.RuntimeMeasurementTable, previewKeys []string) ([]runtimeMeasurementContentWitness, map[string]types.ObservationSourceRef) {
	out := make([]runtimeMeasurementContentWitness, len(tables))
	sources := map[string]types.ObservationSourceRef{}
	wanted := map[string]bool{}
	for _, table := range tables {
		if !table.HasNativeSamplingFacts() && table.EventData == nil {
			wanted[table.ObservationID] = true
		}
	}
	input := types.ObservationLedgerInputFromAgentContext(ctx, 0)
	type witness struct {
		runtimeMeasurementContentWitness
		table string
	}
	witnesses := map[samplingFactViewKey]witness{}
	conflicts := map[samplingFactViewKey]bool{}
	for _, results := range [][]types.ToolResult{input.ToolResults, input.SystemTraceSupplementResults} {
		for _, result := range results {
			for _, record := range result.Observations {
				if !wanted[record.ID] {
					continue
				}
				p, valid := types.DecodeRuntimeMeasurementPublication(record)
				if !valid {
					continue
				}
				source := types.RuntimeObservationPresentationSourceKey(input, result, record)
				query, _ := json.Marshal(p.Source)
				if _, known := sources[string(query)]; !known {
					sources[string(query)] = p.Source
				}
				for _, table := range p.Tables {
					selector := samplingFactViewKey{table.ObservationID, table.View}
					raw, _ := json.Marshal(table)
					candidate := witness{runtimeMeasurementContentWitness{key: runtimeMeasurementContentKey(source, record.Predicate, p, table), dataKey: runtimeMeasurementDataKey(source, record.Predicate, p, table), query: string(query)}, string(raw)}
					if prior, found := witnesses[selector]; found && prior != candidate {
						conflicts[selector] = true
					}
					witnesses[selector] = candidate
				}
			}
		}
	}
	groups := map[string]map[string]bool{}
	dataGroups := map[string]map[string]bool{}
	for i, table := range tables {
		selector := samplingFactViewKey{table.ObservationID, table.View}
		w := witnesses[selector]
		raw, _ := json.Marshal(table)
		if conflicts[selector] || w.key == "" || w.table != string(raw) {
			continue
		}
		out[i] = w.runtimeMeasurementContentWitness
		if groups[w.key] == nil {
			groups[w.key] = map[string]bool{}
		}
		groups[w.key][previewKeys[i]] = true
		if w.dataKey != "" {
			if dataGroups[w.dataKey] == nil {
				dataGroups[w.dataKey] = map[string]bool{}
			}
			dataGroups[w.dataKey][w.key] = true
		}
	}
	for i, w := range out {
		// Different complete note lists require separate content records. Only
		// their independently qualified, whole retained data may share storage.
		if w.dataKey != "" && len(dataGroups[w.dataKey]) > 1 {
			continue
		}
		out[i].dataKey = ""
		// Existing same-query preview aliases keep their stricter contract.
		// Only a genuinely different publication identity needs this layer.
		if len(groups[w.key]) < 2 {
			out[i] = runtimeMeasurementContentWitness{}
		}
	}
	return out, sources
}

type runtimeMeasurementContentPreview struct {
	ref  string
	rows int
}

type runtimeMeasurementContentDictionary struct {
	groups  measurementGroupNavigation
	bodies  map[string]runtimeMeasurementContentPreview
	data    map[string]runtimeMeasurementContentPreview
	queries map[string]string
	// identity is the answer request's identity table and sources the typed
	// source behind each query receipt: a definition is written in the
	// table's spelling, naming the query record it left its stored record
	// to. Every budget is charged the expanded definition (R4), so the
	// selectors shown are today's.
	identity *types.AnswerRequestIdentity
	sources  map[string]types.ObservationSourceRef
}

// Write definitions before references, with the complete selector navigation
// surviving as one record. A failed budget reservation never publishes a body
// receipt or makes a later query look complete. Independent query metadata is
// not borrowed from the first table even when every display byte agrees.
func (d *runtimeMeasurementContentDictionary) write(b *strings.Builder, w runtimeMeasurementContentWitness, table types.RuntimeMeasurementTable, count int, sourceTitle, dimensions string, notes runtimeMeasurementNoteNavigation, publication *answerDocNativePresentationReceipt) (bool, int, int) {
	prior, exists := d.bodies[w.key]
	data, dataExists := d.data[w.dataKey]
	if exists {
		count = prior.rows
	} else if w.dataKey != "" && dataExists {
		count = data.rows
	}
	contentRef := prior.ref
	dataRef := data.ref
	var body string
	var pendingNotes runtimeMeasurementNoteNavigation
	if !exists {
		contentRef = fmt.Sprintf("measurement-content-%d", len(d.bodies)+1)
		// The full note list remains part of the strict body key. Identical
		// data can be interned separately, without borrowing any other's notes.
		// Work on a tentative dictionary until all writes fit their budgets.
		pendingNotes = runtimeMeasurementNoteNavigation{}
		for note, ref := range notes {
			pendingNotes[note] = ref
		}
		var definitions strings.Builder
		noteRefs := pendingNotes.references(&definitions, table.Notes)
		var payload []byte
		if w.dataKey == "" {
			payload, _ = json.Marshal(struct {
				Preview  measurementHandoffPreview `json:"preview"`
				NoteRefs json.RawMessage           `json:"note_refs"`
			}{runtimeMeasurementHandoffPreview(table, count), json.RawMessage(noteRefs)})
		} else {
			if !dataExists {
				dataRef = fmt.Sprintf("measurement-data-%d", len(d.data)+1)
				raw, _ := json.Marshal(runtimeMeasurementHandoffPreview(table, count))
				fmt.Fprintf(&definitions, "- native_measurement_data %s=%s\n", dataRef, raw)
			}
			payload, _ = json.Marshal(struct {
				DataRef  string          `json:"data_ref"`
				NoteRefs json.RawMessage `json:"note_refs"`
			}{dataRef, json.RawMessage(noteRefs)})
		}
		body = definitions.String() + fmt.Sprintf("- native_measurement_content %s=%s\n", contentRef, payload)
	}
	queryRef := d.queries[w.query]
	var definition, writtenDefinition string
	var definitionUses types.AnswerRequestIdentityUses
	if queryRef == "" {
		queryRef = fmt.Sprintf("measurement-query-%d", len(d.queries)+1)
		definition = fmt.Sprintf("- native_measurement_query %s=%s\n", queryRef, w.query)
		writtenDefinition = definition
		if source, known := d.sources[w.query]; known && d.identity != nil {
			var compact []byte
			var err error
			definitionUses = d.identity.Record(func() { compact, err = json.Marshal(d.identity.JSONRef(source)) })
			if err == nil {
				writtenDefinition = fmt.Sprintf("- native_measurement_query %s=%s\n", queryRef, compact)
			} else {
				definitionUses = types.AnswerRequestIdentityUses{}
			}
		}
	}
	title := sourceTitle + d.groups.suffix(table, count)
	navigation := fmt.Sprintf("- observation_id=%q view=%q label=%q%s; query_receipt=%s; content_ref=%s; output_rows=%d; preview_omitted_rows=%d\n", table.ObservationID, table.View, table.Label, title, queryRef, contentRef, len(table.Rows), len(table.Rows)-count)
	if table.MemberSet != nil {
		raw, _ := json.Marshal(table.MemberSet)
		navigation += "  member_set=" + string(raw) + "\n"
	}
	if table.DisplayPopulation != nil {
		raw, _ := json.Marshal(table.DisplayPopulation)
		navigation += "  display_population=" + string(raw) + "\n"
	}
	navigation += dimensions
	// Navigation is reserved before any actual write; the body then uses its
	// independent detail budget. Orphan source titles are harmless metadata.
	if publication != nil && len(definition)+len(navigation) > nativePresentationNavigationByteLimit-publication.navigationBytes {
		publication.navigationOmitted++
		publication.observeMeasurementView(table, false)
		return false, 0, 0
	}
	if !publication.takePresentationBytes(len(body)) {
		publication.writePresentationNavigation(b, fmt.Sprintf("- observation_id=%q view=%q; output_rows=%d; preview_omitted_rows=%d; preview_not_shown=shared_native_detail_budget%s\n", table.ObservationID, table.View, len(table.Rows), len(table.Rows), sourceTitle))
		publication.observeMeasurementView(table, false)
		return false, 0, 0
	}
	b.WriteString(body)
	publication.writePresentationNavigationCharged(b, writtenDefinition+navigation, len(definition)+len(navigation))
	d.groups.published(table)
	d.identity.Commit(definitionUses)
	if d.bodies == nil {
		d.bodies = map[string]runtimeMeasurementContentPreview{}
		d.queries = map[string]string{}
	}
	d.bodies[w.key] = runtimeMeasurementContentPreview{contentRef, count}
	if w.dataKey != "" && !dataExists {
		if d.data == nil {
			d.data = map[string]runtimeMeasurementContentPreview{}
		}
		d.data[w.dataKey] = runtimeMeasurementContentPreview{dataRef, count}
	}
	d.queries[w.query] = queryRef
	for note, ref := range pendingNotes {
		notes[note] = ref
	}
	publication.observeMeasurementViewDetails(table, count == len(table.Rows), true)
	newRows := 0
	if !exists && (w.dataKey == "" || !dataExists) {
		newRows = count
	}
	return true, count, newRows
}
