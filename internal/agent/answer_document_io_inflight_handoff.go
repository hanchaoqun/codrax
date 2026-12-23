package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// A grouped occupancy account has a different ruler from individual IO
// residence/closed-wait witnesses. Keep its bounded roster beside, not inside,
// that account: neither more requests nor more device groups may evict the
// other's measurements. This display never grants target or causal ownership.
func answerDocIOInFlightMeasurementRows(ledger types.ObservationLedger, rm *types.RequestModel) ([]types.ObservationRecord, int) {
	const limit = 10
	var records []types.ObservationRecord
	for _, r := range ledger.Records {
		if r.Origin != types.AnswerEvidenceOriginRuntimeArtifact ||
			!types.RuntimeObservationProducerIsDeterministicQuery(r.Producer) ||
			r.GroundingPolicy != types.ClaimGroundingHard ||
			(r.Predicate != "io_inflight" && r.Predicate != "io_inflight_coverage") {
			continue
		}
		requested := ledger.RuntimeArtifactScopeProfile
		if rm != nil {
			requested = rm.RuntimeArtifactScopeProfile
		}
		scope, qualified := ledger.RuntimeDisplayScope(r, requested)
		if !qualified || scope.HasExplicitTimeWindows() &&
			r.SourceRef.QueryWindowKnown && !scope.ContainsMeasurementWindow(r.SourceRef.QueryWindowStartTs, r.SourceRef.QueryWindowEndTs) {
			continue
		}
		records = append(records, r)
	}
	var selected []types.ObservationRecord
	seen := map[string]bool{}
	add := func(r types.ObservationRecord) {
		// Coalesce only identical publications; different source receipts,
		// windows, population, coverage or values remain independent.
		key, _ := json.Marshal(r)
		if len(selected) < limit && !seen[string(key)] {
			seen[string(key)] = true
			selected = append(selected, r)
		}
	}
	// Reserve one representative of each pairing family, then measured
	// groups. Repeated independent query diagnostics must not consume the
	// entire display before any values appear; omitted receipts stay explicit.
	for _, family := range []string{"block", "storage"} {
		for _, r := range records {
			if r.Predicate == "io_inflight_coverage" && r.Subject == family {
				add(r)
				break
			}
		}
	}
	for _, r := range records {
		if r.Predicate == "io_inflight" {
			add(r)
		}
	}
	for _, r := range records {
		add(r)
	}
	return selected, len(records) - len(selected)
}

func renderAnswerDocIOInFlightMeasurements(ledger types.ObservationLedger, rm *types.RequestModel, lang string) string {
	return renderAnswerDocIOInFlightMeasurementsWithRows(ledger, rm, lang, nil)
}

func renderAnswerDocIOInFlightMeasurementsWithRows(ledger types.ObservationLedger, rm *types.RequestModel, lang string, contextRows *runtimeContextRowPresentation) string {
	rows, omitted := answerDocIOInFlightMeasurementRows(ledger, rm)
	if len(rows) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("#### IO In-Flight Measurements\n\n")
	b.WriteString("- All issuers by source/layer/endpoint family/device/operation. Explain native rows in business terms, don't retell the census. paired_starts_in_window is the intersection of window starts and accepted pairs; pairs may start earlier. Don't count family events as unique IOs or allocate them to rows. Suppressed starts include those in ambiguous cohorts; never add the cohort count. No duration for ambiguous or unfinished starts.\n")
	b.WriteString("- Keep gaps and peaks local, even in the lead. Use the merged row for its domain: its peak may include different operations at once. Four cells count each pair once. Residence extrema use full pairs and named rows, not a slowness threshold. Clip first: union = busy_ms, not peak duration; sum = area (request·ms); area/window = mean, not utilization. Peak >1 proves overlap. Don't divide cumulative peak time equally. " + types.IORequestStateBoundary + " Impact needs dependency evidence. Missing isn't zero.\n")
	fmt.Fprintf(&b, "- rendered_source_rows=%d omitted_source_rows=%d; retain each row's separate pairing coverage and display omissions.\n", len(rows), omitted)
	for _, r := range rows {
		contextRows.write(&b, r, rm, lang, true)
	}
	b.WriteByte('\n')
	return b.String()
}

// One display projection serves finite and causal IO accounts. It copies
// producer fields, never parses prose to join populations or infer authority.
func answerDocIOInFlightDisplayParts(r types.ObservationRecord) []string {
	parts := []string{fmt.Sprintf("summary=%q", r.Summary)}
	for _, key := range []string{types.TraceNoteKeyIOInFlightGroup, types.TraceNoteKeyIOInFlightBasis,
		types.TraceNoteKeyIOInFlightCoverage, types.TraceNoteKeyIOInFlightTimeline,
		types.TraceNoteKeyIOInFlightScope, types.TraceNoteKeyIOInFlightReasons} {
		if value := traceQueryObservationSupplementNoteValue(r, key); value != "" {
			parts = append(parts, fmt.Sprintf("%s=%q", key, value))
		}
	}
	return parts
}
