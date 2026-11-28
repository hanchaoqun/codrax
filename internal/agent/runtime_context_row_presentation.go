package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// One protected ledger render owns these references. They do not escape to a
// later dispatch, authenticate a source, sign publication or alter any ledger.
// The full public typed record AND its renderer-owned row must match; equal
// numbers, names, or model-authored text are not a source/query identity.
type runtimeContextRowPresentation struct {
	rows map[string]string
	// identity is the answer request's identity table: rows are written in
	// its compact spelling, while every choice between a reference and a
	// full row is made on the expanded spelling, so the rows chosen are the
	// rows today's request carries (R-378-7 §3, R4).
	identity *types.AnswerRequestIdentity
}

func runtimeContextRowKey(record types.ObservationRecord, body string) string {
	ref := record.SourceRef
	if record.ID == "" || record.Origin != types.AnswerEvidenceOriginRuntimeArtifact ||
		!types.RuntimeObservationProducerIsDeterministicQuery(record.Producer) || record.GroundingPolicy != types.ClaimGroundingHard ||
		ref.Path == "" || ref.QueryScopeID == "" || ref.PayloadRef == "" {
		return ""
	}
	if _, _, known := types.TraceObservationContinuousQueryWindow(ref); !known {
		return ""
	}
	key, err := json.Marshal(struct {
		Record types.ObservationRecord
		Body   string
	}{record, body})
	if err != nil {
		return ""
	}
	return string(key)
}

func (p *runtimeContextRowPresentation) write(b *strings.Builder, record types.ObservationRecord, rm *types.RequestModel, lang string, canonical bool) {
	body := answerDocBoundedRuntimeFactAuthorityRow(record, rm, lang)
	source := runtimeContextRowSource(record.SourceRef, record.SourceRef)
	key := runtimeContextRowKey(record, body)
	// What the request writes: the same row in the identity table's
	// spelling. The choices below read the expanded row above.
	var identity *types.AnswerRequestIdentity
	if p != nil {
		identity = p.identity
	}
	writtenBody, writtenSource := body, source
	var bodyUses, sourceUses types.AnswerRequestIdentityUses
	if identity != nil {
		bodyUses = identity.Record(func() { writtenBody = answerDocBoundedRuntimeFactAuthorityRowWithIdentity(record, rm, lang, identity) })
		sourceUses = identity.Record(func() {
			writtenSource = runtimeContextRowSource(record.SourceRef, identity.RowRef(record.ID, record.SourceRef))
		})
	}
	if p != nil && key != "" {
		if ref := p.rows[key]; ref != "" {
			alias := fmt.Sprintf("  - id=`%s`; context_row_ref=%q%s; reuse the complete earlier row, with this section's boundaries unchanged.\n", record.ID, ref, source)
			if len(alias) < len(body)+len(source)+len("  - \n") {
				fmt.Fprintf(b, "  - id=`%s`; context_row_ref=%q%s; reuse the complete earlier row, with this section's boundaries unchanged.\n", record.ID, ref, writtenSource)
				identity.Commit(sourceUses)
				return
			}
		} else if canonical {
			if p.rows == nil {
				p.rows = make(map[string]string)
			}
			ref := fmt.Sprintf("context-row-%d", len(p.rows)+1)
			// The definition is actually written before a later consumer can
			// reference it. Both live in the same protected ledger group.
			fmt.Fprintf(b, "  - %s%s; context_row_id=%q\n", writtenBody, writtenSource, ref)
			identity.Commit(types.MergeAnswerRequestIdentityUses(bodyUses, sourceUses))
			p.rows[key] = ref
			return
		}
	}
	identity.Commit(bodyUses)
	if canonical {
		writtenBody += writtenSource
		identity.Commit(sourceUses)
	}
	fmt.Fprintf(b, "  - %s\n", writtenBody)
}

// runtimeContextRowSource is a context row's source receipt: the capture it
// was read from and the stored result, unless the identity table left the
// stored result to the query record the row's id names (rendered is then
// the render copy of original).
func runtimeContextRowSource(original, rendered types.ObservationSourceRef) string {
	if rendered.PayloadRef == "" && original.PayloadRef != "" {
		return fmt.Sprintf("; source_path=%q", rendered.Path)
	}
	return fmt.Sprintf("; source_path=%q; query_result=%q", rendered.Path, rendered.PayloadRef)
}
