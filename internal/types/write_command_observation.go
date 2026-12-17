package types

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
)

// WriteCommandObservation records which requested invocation owns one
// observation. Argv includes argv[0]; WorkingDir is relative to the applied
// worktree. No plan field in this type is executable or a terminal receipt.
type WriteCommandObservation struct {
	Channel    string   `json:"channel"`
	WorkingDir string   `json:"working_dir"`
	Argv       []string `json:"argv"`
	// Only an exact excerpt describing a still-unresolved outcome. Neither
	// the excerpt nor an inferred argv may certify or execute a process.
	UnresolvedRequestQuote string `json:"unresolved_request_quote,omitempty"`
	// Lexical evidence only, not an authority to execute or a user-intent verdict.
	LiteralSupport string `json:"literal_support,omitempty"`
}

const (
	WriteCommandStdout               = "stdout"
	WriteCommandExitCode             = "exit_code"
	WriteConstraintUnresolvedCommand = "unresolved_command_request"
	WriteCommandUnspecified          = "unspecified"
	WriteCommandArgvMention          = "argv_mentioned_cwd_proposed"
	WriteCommandScopedMention        = "argv_and_cwd_mentioned_together"
	independentCommandNotObserved    = "independent_command_execution_not_observed"
)

// SpecID identifies a specification, not any execution instance. Length and
// element boundaries are preserved (joining argv on spaces is ambiguous).
func (o *WriteCommandObservation) SpecID() string {
	if o == nil || o.UnresolvedRequestQuote != "" {
		return ""
	}
	data, _ := json.Marshal([]any{"requested_command_v1", o.WorkingDir, o.Argv})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ExpectedForDisplay preserves existing framing for ordinary contracts. A
// stdout comparator, however, may include significant newlines or spaces.
func (c WriteBehaviorContract) ExpectedForDisplay() string {
	if c.CommandObservation != nil && c.CommandObservation.Channel != WriteCommandExitCode {
		b, _ := json.Marshal(c.Expected)
		return string(b)
	}
	return c.Expected
}

// Framing renders short specifications atomically and never emits a partial
// executable expression for long argv. The full spec stays in the plan.
func (o *WriteCommandObservation) Framing() string {
	if o == nil {
		return ""
	}
	if o.UnresolvedRequestQuote != "" {
		return "unresolved independent outcome (" + o.Channel + "); clarify the invocation, working directory and any unspecified channel. No process is authorized or observed."
	}
	b, _ := json.Marshal(o)
	if len(b) > 180 {
		if o.LiteralSupport != "" {
			return "proposed_command_only=" + o.SpecID() + " channel=" + o.Channel + " literal_support=" + o.LiteralSupport
		}
		return "requested_command_only=" + o.SpecID() + " channel=" + o.Channel + " (argv/cwd omitted from preview; full spec in contract)"
	}
	if o.LiteralSupport != "" {
		return "proposed_command_only=" + string(b)
	}
	return "requested_command_only=" + string(b)
}

// A declaration for another process is neither ordinary test coverage nor
// ordinary test debt. Narrow only the two synthesized missing-ref sets;
// a failed assertion, unavailable runner or unknown diagnostic is not a
// missing declaration. Production and reloaded reports share this boundary.
func ordinaryContractProjection(r VerificationConfidenceRecord) bool {
	switch r.Status {
	case "satisfied":
		return VerificationConfidenceRecordIsContractWitness(r) || r.Category == "probe_placement_refs"
	case "missing":
		return (r.Source == "verification_probe" && r.Category == "probe_contract_refs" && r.ReasonCode == VerificationProbeMissingRequiredContractReasonCode) ||
			(r.Source == "project_test_observation" && r.Category == "project_test_contract_refs" && r.ReasonCode == VerificationProjectTestAssertionNotObservedReasonCode)
	}
	return false
}

// IndependentCommandConfidence keeps genuine test/probe observations for
// their own refs. A typed invocation requires evidence of another process;
// ordinary runners produce no such receipt. Default to missing before the
// supervised observer's separate receipt is checked on emission and reload.
func IndependentCommandConfidence(plan *ChangePlan, in []VerificationConfidenceRecord) []VerificationConfidenceRecord {
	var refs []string
	bound := map[string]bool{}
	for _, c := range ChangePlanVerificationBehaviorContracts(plan) {
		if c.CommandObservation != nil && IsHardRequiredWriteBehaviorContract(c) {
			id := strings.TrimSpace(c.ID)
			bound[id] = true
			refs = append(refs, id)
		}
	}
	if len(bound) == 0 {
		for i, r := range in {
			if strings.TrimSpace(r.Category) == "independent_command_observations" {
				out := append([]VerificationConfidenceRecord(nil), in[:i]...)
				for _, other := range in[i+1:] {
					if strings.TrimSpace(other.Category) != "independent_command_observations" {
						out = append(out, other)
					}
				}
				return out
			}
		}
		return in
	}
	out := make([]VerificationConfidenceRecord, 0, len(in)+1)
	for _, r := range in {
		// Regenerate the system-owned disclosure for the current contract set.
		if strings.TrimSpace(r.Category) == "independent_command_observations" {
			continue
		}
		if len(r.ContractRefs) > 0 && ordinaryContractProjection(r) {
			var kept []string
			for _, id := range r.ContractRefs {
				if !bound[strings.TrimSpace(id)] {
					kept = append(kept, id)
				}
			}
			if len(kept) == 0 {
				continue
			}
			r.ContractRefs = kept
		}
		out = append(out, r)
	}
	sort.Strings(refs)
	return append(out, VerificationConfidenceRecord{Source: "command_observation", Category: "independent_command_observations", Status: "missing", Severity: "warning", ReasonCode: independentCommandNotObserved, ContractRefs: refs, Detail: "Requested process observations have no independent execution receipt on the applied revision. A test or probe result is not this process's stdout or exit status."})
}
