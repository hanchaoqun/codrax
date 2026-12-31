package types

import (
	"regexp"
	"strings"
)

// write_behavior_contract_witness.go — V5-1 (colleague_merge_audit §40.10):
// the contract-kind → witness-kind matrix. A verification-confidence record
// may discharge a behavior contract only when the KIND of witness it carries
// is one the contract's KIND admits. The write-domain form of the §29.21 proof
// lane: static presence never mints a runtime observation. `file_layout` is
// the only kind a post-apply source/file-system reading can satisfy; every
// runtime kind needs an executed verification probe or project test.
//
// This table is the single source for the ledger/profile consumers, the
// controller coverage row, the producer census and the analyzer teaching
// (WriteBehaviorContractKindWitnessTeaching) — R2' same-source rule.

// WriteBehaviorWitnessKind names the closed set of witness sources a
// VerificationConfidenceRecord can carry.
type WriteBehaviorWitnessKind string

const (
	// WriteBehaviorWitnessVerificationProbe: an executed, identity-coupled
	// verification probe passed and referenced the contract.
	WriteBehaviorWitnessVerificationProbe WriteBehaviorWitnessKind = "verification_probe"
	// WriteBehaviorWitnessProjectTest: an exact typed project-test candidate
	// executed successfully and its declared observation named the contract.
	WriteBehaviorWitnessProjectTest WriteBehaviorWitnessKind = "project_test"
	// WriteBehaviorWitnessSourceText: a plan-owned post-apply source line,
	// bound through the applied PatchEffect, matched the contract value.
	WriteBehaviorWitnessSourceText WriteBehaviorWitnessKind = "source_text"
)

// AllWriteBehaviorWitnessKinds is the closed witness set in stable order.
func AllWriteBehaviorWitnessKinds() []WriteBehaviorWitnessKind {
	return []WriteBehaviorWitnessKind{
		WriteBehaviorWitnessVerificationProbe,
		WriteBehaviorWitnessProjectTest,
		WriteBehaviorWitnessSourceText,
	}
}

// IsKnownWriteBehaviorWitnessKind reports membership in the closed set.
func IsKnownWriteBehaviorWitnessKind(v WriteBehaviorWitnessKind) bool {
	switch v {
	case WriteBehaviorWitnessVerificationProbe, WriteBehaviorWitnessProjectTest, WriteBehaviorWitnessSourceText:
		return true
	default:
		return false
	}
}

// WriteBehaviorContractWitnessKinds is THE matrix: the witness kinds that may
// discharge a contract of the given kind. file_layout is the only kind a
// source reading can satisfy. Every other known kind — and, exactly like
// NormalizeWriteBehaviorContracts (which defaults an unknown kind to
// observable), any unknown or unnormalized kind reaching the verifier
// through a persisted plan — admits executed witnesses only; an unknown
// kind therefore never becomes an obligation nothing can discharge.
func WriteBehaviorContractWitnessKinds(kind WriteBehaviorContractKind) []WriteBehaviorWitnessKind {
	if kind == WriteBehaviorFileLayout {
		return []WriteBehaviorWitnessKind{
			WriteBehaviorWitnessVerificationProbe,
			WriteBehaviorWitnessProjectTest,
			WriteBehaviorWitnessSourceText,
		}
	}
	return []WriteBehaviorWitnessKind{
		WriteBehaviorWitnessVerificationProbe,
		WriteBehaviorWitnessProjectTest,
	}
}

// WriteBehaviorWitnessSatisfies reports whether (kind, witness) is in the
// matrix.
func WriteBehaviorWitnessSatisfies(kind WriteBehaviorContractKind, witness WriteBehaviorWitnessKind) bool {
	for _, allowed := range WriteBehaviorContractWitnessKinds(kind) {
		if allowed == witness {
			return true
		}
	}
	return false
}

// WriteBehaviorSourceLiteralOperator is the exact source-line witness
// vocabulary, not a proof that the location or expected value is grounded.
func WriteBehaviorSourceLiteralOperator(op WriteBehaviorOperator) bool {
	switch op {
	case WriteBehaviorOpEquals, WriteBehaviorOpNotEquals, WriteBehaviorOpContains, WriteBehaviorOpNotContains:
		return true
	default:
		return false
	}
}

// The display parser accepts lists and can show a representative first line.
// A literal comparison must instead name exactly one operand in the raw ref.
var writeSourceLineSpec = regexp.MustCompile(`^[0-9]+([[:space:]]*-[[:space:]]*[0-9]+)?$`)
var writeSourceEmbeddedLocator = regexp.MustCompile(`:[0-9]+([[:space:]]*-[[:space:]]*[0-9]+)?[,，、;；|[:space:]]`)

// ParseWriteSourceComparisonLine resolves a literal's single source operand.
// A closed range with identical endpoints is explicit too; a citation list
// or a second source coordinate is not, even when its first item matches.
func ParseWriteSourceComparisonLine(ref string) (AnswerSourceLocationSurface, bool) {
	raw, ok := singleWriteSourceSpan(ref)
	if !ok {
		return AnswerSourceLocationSurface{}, false
	}
	loc, ok := ParseAnswerSourceLocationSurface(raw)
	if !ok || loc.LineStart != loc.LineEnd {
		return AnswerSourceLocationSurface{}, false
	}
	return loc, true
}

// Check the whole coordinate before a display parser can collapse a list
// or an unfinished range. Callers still validate the path and line bounds.
func singleWriteSourceSpan(ref string) (string, bool) {
	raw := strings.Trim(strings.TrimSpace(ref), "`'\" ")
	at := strings.LastIndexByte(raw, ':')
	if at < 1 || !writeSourceLineSpec.MatchString(strings.TrimSpace(raw[at+1:])) {
		return "", false
	}
	for file := raw[:at]; strings.Contains(file, ":"); {
		span := writeSourceEmbeddedLocator.FindStringIndex(file)
		if span == nil {
			break
		}
		if HasCodeOrConfigPathSuffix(file[:span[0]]) {
			return "", false
		}
		file = file[span[1]:]
	}
	return raw, true
}

const WriteBehaviorSourceOutlineTeaching = WriteFunctionPairTeaching + " A bare source outline (kind=file_layout with operator=satisfies or omitted) is planning context: set required=false. A source citation does not prove runtime behavior. For required runtime behavior, choose the matching runtime kind and an observable assertion; do not invent a required implementation spelling. For a required source-line check, use equals/not_equals/contains/not_contains with a concrete literal and one source location: evidence_ref names the exact file:line whose post-change text is compared to expected. Tests and callers explaining the requirement are supporting context, not that operand; do not substitute their lines or a list of locations. A pre-change reference is not proof of the new text. An explicitly required source value stays required and unverified if its line cannot be mapped unambiguously. If a source-layout outcome genuinely needs executed verification, describe its independently grounded comparator, transition observation, or typed placement instead of a bare satisfies outline."

// IsWriteBehaviorSourceOutline identifies the weak source-observable shape
// only at the current analyzer admission seam. Persisted contracts and
// executable witness checks keep their existing meaning. No expected value,
// source text or user wording is interpreted as a requirement type.
func IsWriteBehaviorSourceOutline(c WriteBehaviorContract) bool {
	if c.IndependentFunctions != nil && c.ValidIndependentFunctions() {
		return false
	}
	kind := WriteBehaviorContractKind(strings.ToLower(strings.TrimSpace(string(c.Kind))))
	op := WriteBehaviorOperator(strings.ToLower(strings.TrimSpace(string(c.Operator))))
	if !WriteBehaviorWitnessSatisfies(kind, WriteBehaviorWitnessSourceText) || (op != "" && op != WriteBehaviorOpSatisfies) ||
		strings.EqualFold(strings.TrimSpace(string(c.Polarity)), string(WriteBehaviorPolarityObserved)) {
		return false
	}
	if NormalizeWriteRenderedTextPlacement(c.Placement, c.Expected) != nil {
		return false
	}
	if cmp := normalizeWriteBehaviorComparator(c.Comparator, WriteBehaviorOpSatisfies); cmp != nil &&
		cmp.Subject != "" && cmp.Expected != "" && cmp.EvidenceRef != "" && cmp.Operator != WriteBehaviorOpSatisfies {
		return false
	}
	if transition := NormalizeWriteBehaviorTransition(c.Transition); transition != nil {
		for _, step := range transition.Steps {
			if (step.Phase == WriteBehaviorTransitionObservation || step.Phase == WriteBehaviorTransitionPostcondition) && step.EvidenceRef != "" && step.Expected != "" {
				return false
			}
		}
	}
	return true
}

// verificationConfidenceContractCategories are the record categories that
// speak about behavior contracts by contract_ref. Rendered-text placement
// records bind placement_refs and stay on their own lane.
var verificationConfidenceContractCategories = map[string]bool{
	"probe_contract_refs":        true,
	"probe_soft_contract_refs":   true,
	"project_test_contract_refs": true,
	"source_contract_refs":       true,
}

// VerificationConfidenceRecordIsContractWitness reports whether the record's
// category is a behavior-contract lane (any status).
func VerificationConfidenceRecordIsContractWitness(rec VerificationConfidenceRecord) bool {
	return verificationConfidenceContractCategories[strings.TrimSpace(rec.Category)]
}

// WriteBehaviorWitnessKindForConfidenceCategory maps a producer category to
// the witness kind that category can only ever carry. It is the legacy
// fallback for records persisted before WitnessKind was stamped, and the
// consistency reference the producer census checks against.
func WriteBehaviorWitnessKindForConfidenceCategory(category string) (WriteBehaviorWitnessKind, bool) {
	switch strings.TrimSpace(category) {
	case "probe_contract_refs", "probe_soft_contract_refs", "probe_placement_refs":
		return WriteBehaviorWitnessVerificationProbe, true
	case "project_test_contract_refs":
		return WriteBehaviorWitnessProjectTest, true
	case "source_contract_refs":
		return WriteBehaviorWitnessSourceText, true
	default:
		return "", false
	}
}

// VerificationConfidenceRecordWitnessKind resolves the record's witness kind:
// the stamped field when present, else the category fallback. A stamp that
// contradicts the only witness its category can carry is not trusted (the
// category is the producer's structural fact; the stamp must agree with it).
func VerificationConfidenceRecordWitnessKind(rec VerificationConfidenceRecord) (WriteBehaviorWitnessKind, bool) {
	byCategory, categoryKnown := WriteBehaviorWitnessKindForConfidenceCategory(rec.Category)
	if stamped := WriteBehaviorWitnessKind(strings.TrimSpace(string(rec.WitnessKind))); stamped != "" {
		if !IsKnownWriteBehaviorWitnessKind(stamped) || (categoryKnown && stamped != byCategory) {
			return "", false
		}
		return stamped, true
	}
	return byCategory, categoryKnown
}

// VerificationConfidenceRecordCoversContract is the single covering
// predicate: a satisfied contract-lane record whose witness kind the
// contract's kind admits, naming the contract by exact id.
func VerificationConfidenceRecordCoversContract(rec VerificationConfidenceRecord, contract WriteBehaviorContract) bool {
	if contract.IndependentFunctions != nil || rec.Source == relationWitnessSource {
		return contract.ValidIndependentFunctions() && rec.Source == relationWitnessSource &&
			rec.Category == "source_contract_refs" && rec.Status == "satisfied" && rec.WitnessKind == WriteBehaviorWitnessSourceText &&
			len(rec.ContractRefs) == 1 && rec.ContractRefs[0] == contract.ID &&
			rec.structuralContractDigest != "" && rec.structuralContractDigest == commandDigest(contract)
	}
	// Only the verified report projection carries this private contract stamp.
	if contract.CommandObservation != nil {
		return rec.Status == "satisfied" && rec.Category == "independent_command_observations" &&
			len(rec.ContractRefs) == 1 && rec.ContractRefs[0] == contract.ID &&
			rec.independentContractDigest != "" && rec.independentContractDigest == commandDigest(contract)
	}
	if strings.TrimSpace(rec.Status) != "satisfied" || !VerificationConfidenceRecordIsContractWitness(rec) {
		return false
	}
	witness, ok := VerificationConfidenceRecordWitnessKind(rec)
	if !ok || !WriteBehaviorWitnessSatisfies(contract.Kind, witness) {
		return false
	}
	id := strings.TrimSpace(contract.ID)
	if id == "" {
		return false
	}
	for _, ref := range rec.ContractRefs {
		if strings.TrimSpace(ref) == id {
			return true
		}
	}
	return false
}

// CoveredWriteBehaviorContractIDs returns the ids of the given contracts that
// some record covers under the matrix.
func CoveredWriteBehaviorContractIDs(contracts []WriteBehaviorContract, records []VerificationConfidenceRecord) map[string]struct{} {
	out := map[string]struct{}{}
	for _, contract := range contracts {
		for _, rec := range records {
			if VerificationConfidenceRecordCoversContract(rec, contract) {
				out[strings.TrimSpace(contract.ID)] = struct{}{}
				break
			}
		}
	}
	// A cumulative projection may contain an older, unbound contract with
	// the same ref. Its own observation remains valid in its own report, but
	// the shared id alone cannot cover the independent command obligation.
	for _, c := range contracts {
		if (c.CommandObservation != nil || c.IndependentFunctions != nil) && IsHardRequiredWriteBehaviorContract(c) {
			witnessed := false
			for _, rec := range records {
				if VerificationConfidenceRecordCoversContract(rec, c) {
					witnessed = true
					break
				}
			}
			if !witnessed {
				delete(out, strings.TrimSpace(c.ID))
			}
		}
	}
	return out
}

// WriteBehaviorContractKindWitnessTeaching renders the matrix as the one
// sentence the analyzer schema and skill prompt both carry (R2' same source).
// It names contract kinds and witness sources in analyzer vocabulary only.
func WriteBehaviorContractKindWitnessTeaching() string {
	var sourceKinds, runtimeKinds []string
	for _, kind := range AllWriteBehaviorContractKinds() {
		if WriteBehaviorWitnessSatisfies(kind, WriteBehaviorWitnessSourceText) {
			sourceKinds = append(sourceKinds, string(kind))
		} else {
			runtimeKinds = append(runtimeKinds, string(kind))
		}
	}
	return "Choose kind by how the contract can be witnessed: " + strings.Join(sourceKinds, ", ") +
		" describes what the repository must contain after the change (files, sections, declarations that must be present) and can be read from the changed files; " +
		strings.Join(runtimeKinds, ", ") + " describe runtime facts. For ordinary contracts not bound to a separately requested invocation, use an executed verification probe or project test. State the runtime outcome rather than the source text that produces it (citing the producing line in evidence_ref is fine). " +
		"For native test proof a cited test line must be inside the asserting method. Cite the actual assertion, not a module import or shared setup. " +
		"Execution alone does not prove a contract: the executor must supply a compatible assertion witness. A Python plain probe's changed-target execution observation is not a per-contract assertion witness; use an available native project assertion or disclose the unverified behavior boundary. Do not relabel a runtime requirement as file_layout merely to obtain a source-readable witness."
}
