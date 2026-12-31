package types

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"
)

// WriteFunctionPair describes a source-level relation, never runtime behavior.
type WriteFunctionPair struct {
	First  string `json:"first"`
	Second string `json:"second"`
}

const WriteFunctionPairTeaching = `For an explicit requirement that two top-level Python functions in one changed file be independent, use one file_layout contract: subject is the repo-relative .py path, independent_functions={"first":"foo","second":"bar"} using the actual names, operator=satisfies, expected="", required=true and evidence_ref citing the source. The verifier checks definitions without executing them. Keep runtime requirements separate. No test or probe contract_refs for this relation.`

func (p WriteFunctionPair) Framing() string {
	return "independent_functions=" + p.First + "," + p.Second + " (automatic source check only; no probe or test refs)"
}

var functionIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z_0-9]{0,127}$`)

// PythonFunctionSubject is a declaration selector for navigation only. An
// exact call, structural relation or source-text assertion has its own scope.
func (c WriteBehaviorContract) PythonFunctionSubject() (file, name string, ok bool) {
	file, name, ok = strings.Cut(c.Subject, "::")
	if !ok || c.Kind != WriteBehaviorObservable || c.ID == "" || !c.Required ||
		IsPlanningOnlyWriteBehaviorContract(c) || c.Polarity == WriteBehaviorPolarityObserved ||
		c.CommandObservation != nil || c.IndependentFunctions != nil || c.Placement != nil ||
		c.Comparator != nil || c.Transition != nil || !functionIdentifier.MatchString(name) ||
		!probeTargetRelativePath(file) || path.Ext(file) != ".py" || strings.ContainsAny(file, ":\\\x00\r\n\t") {
		return "", "", false
	}
	return file, name, true
}

func (c WriteBehaviorContract) ValidIndependentFunctions() bool {
	p := c.IndependentFunctions
	return p != nil && p.First != p.Second && functionIdentifier.MatchString(p.First) && functionIdentifier.MatchString(p.Second) &&
		c.Kind == WriteBehaviorFileLayout && (c.Operator == "" || c.Operator == WriteBehaviorOpSatisfies) &&
		(c.Polarity == "" || c.Polarity == WriteBehaviorPolarityExpected) && c.Expected == "" && c.Required &&
		strings.TrimSpace(c.ID) != "" && strings.TrimSpace(c.EvidenceRef) != "" &&
		c.CommandObservation == nil && c.Comparator == nil && c.Transition == nil && c.Placement == nil &&
		path.Ext(c.Subject) == ".py" && path.Clean(c.Subject) == c.Subject && !path.IsAbs(c.Subject) &&
		!strings.HasPrefix(c.Subject, "../") && !strings.ContainsAny(c.Subject, "\\\x00\r\n")
}

const relationWitnessSource = "verified_function_relation"
const relationUnobserved = "function_relation_unverified"

// A receipt is valid only within the verifier process and original report,
// including JSON store/reload. Do not persist code or trust a coverage label.
type FunctionRelationReceipt struct {
	ContractID   string `json:"contract_id"`
	SourceSHA256 string `json:"source_sha256"`
	Lines        [2]int `json:"lines"`
	Seal         string `json:"seal"`
}

func (r FunctionRelationReceipt) seal(plan *ChangePlan, report *ChangeReport, d VerificationDeliverySnapshot, c WriteBehaviorContract) string {
	r.Seal = ""
	mac := hmac.New(sha256.New, independentSealKey[:])
	if err := json.NewEncoder(mac).Encode([]any{relationWitnessSource, r, report.GeneratedAt.UTC(), report.PlanID, report.Channel, PlanFingerprint(plan), d, c}); err != nil {
		return ""
	}
	return hex.EncodeToString(mac.Sum(nil))
}

// RecordIndependentFunctions is only called by the verifier after checking
// the full syntax tree against the current committed and working bytes.
func RecordIndependentFunctions(plan *ChangePlan, report *ChangeReport, d VerificationDeliverySnapshot, c WriteBehaviorContract, digest string, lines [2]int) {
	r := FunctionRelationReceipt{ContractID: c.ID, SourceSHA256: digest, Lines: lines}
	r.Seal = r.seal(plan, report, d, c)
	report.FunctionRelations = append(report.FunctionRelations, r)
}

func verifiedFunctionRelation(plan *ChangePlan, report *ChangeReport, c WriteBehaviorContract) bool {
	if !c.ValidIndependentFunctions() || !IsHardRequiredWriteBehaviorContract(c) || plan == nil || report == nil || plan.ID != report.PlanID ||
		report.GeneratedAt.IsZero() || report.Channel != ChangeReportChannelPostApplyVerify || len(report.FunctionRelations) == 0 {
		return false
	}
	d, ok := ResolveVerificationDelivery(plan)
	if !ok || !d.Valid() || !slices.ContainsFunc(d.PatchEffect.Files, func(f PatchEffectFile) bool { return f.Path == c.Subject }) {
		return false
	}
	found := false
	for _, r := range report.FunctionRelations {
		if r.ContractID != c.ID {
			continue
		}
		if found || r.Seal == "" || r.Lines[0] <= 0 || r.Lines[1] <= 0 || r.Lines[0] == r.Lines[1] || !probeTargetDigest(r.SourceSHA256) ||
			!hmac.Equal([]byte(r.Seal), []byte(r.seal(plan, report, d, c))) {
			return false
		}
		found = true
	}
	return found
}

func effectiveFunctionRelations(plan *ChangePlan, report *ChangeReport, rows []VerificationConfidenceRecord) []VerificationConfidenceRecord {
	rows = slices.DeleteFunc(rows, func(r VerificationConfidenceRecord) bool { return r.Source == relationWitnessSource })
	if report == nil || len(report.FunctionRelations) == 0 {
		return rows
	}
	for _, c := range ChangePlanVerificationBehaviorContracts(plan) {
		if !verifiedFunctionRelation(plan, report, c) {
			continue
		}
		rows = append(rows, VerificationConfidenceRecord{Source: relationWitnessSource, Category: "source_contract_refs", ContractRefs: []string{c.ID},
			WitnessKind: WriteBehaviorWitnessSourceText, Status: "satisfied", Severity: "info", ReasonCode: "independent_functions_observed",
			Detail: "The two top-level definitions are structurally independent in the delivered source. This is not a runtime assertion.", structuralContractDigest: commandDigest(c)})
	}
	return rows
}
