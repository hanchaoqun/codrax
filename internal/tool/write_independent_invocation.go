package tool

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/toolparam"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Input proposal only, never fed to exec or used to infer user authorization.
type writeRequestedInvocation struct {
	Argv        []string `json:"argv"`
	WorkingDir  string   `json:"working_dir"`
	StdoutRef   string   `json:"stdout_contract_ref,omitempty"`
	ExitCodeRef string   `json:"exit_code_contract_ref,omitempty"`
	// Inline reports have no behavior_contracts[] input address.
	inlineReports map[string]bool
}

const writeInvocationCountLimit = 12
const writeInvocationArgLimit = 64

func writeRequestedInvocationsSchema() map[string]any {
	channel := func(comparison string) map[string]any {
		return map[string]any{
			"type":        []string{"string", "object"},
			"minLength":   1, // Empty strings are reserved for omitted channels after decoding.
			"description": "Omit unused channels. Report only: {\"report_as\":\"new-id\"}. For a comparison: " + comparison,
			"required":    []string{"report_as"}, "additionalProperties": false,
			"properties": map[string]any{"report_as": map[string]any{"type": "string", "minLength": 1}},
		}
	}
	return map[string]any{"type": "array", "maxItems": writeInvocationCountLimit, "x-codrax-exact-shape": true,
		"description": "Declare each separately requested command once: argv is an array starting with the program, not a shell wrapper. A direct function call is a behavior check, not another process. Use run_existing_test for file-selected tests; omit your chosen test runner and its runner-only stdout/exit contracts. " + types.WriteCommandReportTeaching + " This is not authorization or execution; only a matching independent receipt could establish the outcome, not a suite or probe. See top-level constraints for optional citations or unresolved commands.",
		"items": map[string]any{"type": "object", "additionalProperties": false, "required": []string{"argv", "working_dir"}, "anyOf": []map[string]any{{"required": []string{"stdout_contract_ref"}}, {"required": []string{"exit_code_contract_ref"}}},
			"properties": map[string]any{
				"argv":                   map[string]any{"type": "array", "minItems": 1, "maxItems": writeInvocationArgLimit, "items": map[string]any{"type": "string"}, "description": "Program and exact argument values. Quoting used to group words belongs in a verbatim citation, not in the argument value."},
				"working_dir":            map[string]any{"type": "string", "description": "Canonical repository-relative directory; use . for its root."},
				"stdout_contract_ref":    channel("ID of the stdout or command_result contract."),
				"exit_code_contract_ref": channel("ID of the command_result contract for exit status."),
			}},
	}
}

// Keep generated reports separate until their ownership is unambiguous.
// A generated row has no behavior_contracts[] address in the input.
func decodeWriteRequestedInvocations(raw json.RawMessage) ([]writeRequestedInvocation, []types.WriteBehaviorContract, error) {
	if len(raw) == 0 {
		return nil, nil, nil
	}
	// In particular, reject nulls before decoding into Go strings.
	schema, _ := json.Marshal(writeRequestedInvocationsSchema())
	if err := toolparam.Validate(raw, schema); err != nil {
		return nil, nil, fmt.Errorf("command_invocations: %w", err)
	}
	var wire []struct {
		Argv       []string        `json:"argv"`
		WorkingDir string          `json:"working_dir"`
		Stdout     json.RawMessage `json:"stdout_contract_ref"`
		ExitCode   json.RawMessage `json:"exit_code_contract_ref"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, nil, err
	}
	specs := make([]writeRequestedInvocation, len(wire))
	var reports []types.WriteBehaviorContract
	for i, entry := range wire {
		s := &specs[i]
		s.Argv, s.WorkingDir = entry.Argv, entry.WorkingDir
		for _, ch := range []struct {
			input   json.RawMessage
			ref     *string
			channel string
			kind    types.WriteBehaviorContractKind
		}{
			{entry.Stdout, &s.StdoutRef, types.WriteCommandStdout, types.WriteBehaviorStdout},
			{entry.ExitCode, &s.ExitCodeRef, types.WriteCommandExitCode, types.WriteBehaviorCommandResult},
		} {
			if len(ch.input) == 0 {
				continue
			}
			if ch.input[0] == '"' {
				if err := json.Unmarshal(ch.input, ch.ref); err != nil {
					return nil, nil, err
				}
				continue
			}
			var decl struct {
				ID string `json:"report_as"`
			}
			if err := json.Unmarshal(ch.input, &decl); err != nil || decl.ID == "" || strings.TrimSpace(decl.ID) != decl.ID {
				return nil, nil, fmt.Errorf("command_invocations[%d].%s_contract_ref.report_as needs a fresh ID without outer whitespace", i, ch.channel)
			}
			*ch.ref = decl.ID
			if s.inlineReports == nil {
				s.inlineReports = make(map[string]bool)
			}
			s.inlineReports[ch.channel] = true
			reports = append(reports, types.WriteBehaviorContract{
				ID: decl.ID, Kind: ch.kind, Required: true, Polarity: types.WriteBehaviorPolarityExpected,
				Operator: types.WriteBehaviorOpSatisfies, Subject: ch.channel,
			})
		}
	}
	return specs, reports, nil
}

func validateWriteInvocationSpecs(specs []writeRequestedInvocation, contracts []types.WriteBehaviorContract) error {
	if len(specs) > writeInvocationCountLimit {
		return fmt.Errorf("command_invocations exceeds the %d-entry budget", writeInvocationCountLimit)
	}
	for i, c := range contracts {
		if c.CommandObservation != nil {
			return fmt.Errorf("behavior_contracts[%d].command_observation is producer-owned; use command_invocations", i)
		}
	}
	seen := map[string]bool{}
	for i, s := range specs {
		if !fs.ValidPath(s.WorkingDir) || !filepath.IsLocal(s.WorkingDir) || strings.ContainsAny(s.WorkingDir, "\x00\\:") || len(s.WorkingDir) > 4096 {
			return fmt.Errorf("command_invocations[%d].working_dir must be one canonical repository-relative directory or .", i)
		}
		if len(s.Argv) == 0 || len(s.Argv) > writeInvocationArgLimit || strings.TrimSpace(s.Argv[0]) == "" {
			return fmt.Errorf("command_invocations[%d].argv requires a nonblank program and at most %d argv elements", i, writeInvocationArgLimit)
		}
		n := 0
		for _, a := range s.Argv {
			n += len(a)
			if strings.IndexByte(a, 0) >= 0 || n > 16384 {
				return fmt.Errorf("command_invocations[%d].argv contains NUL or exceeds 16384 bytes", i)
			}
		}
		key := (&types.WriteCommandObservation{WorkingDir: s.WorkingDir, Argv: s.Argv}).SpecID()
		if seen[key] {
			return fmt.Errorf("command_invocations[%d] repeats the same argv and directory; bind both channels on one entry", i)
		}
		seen[key] = true
		if s.StdoutRef == "" && s.ExitCodeRef == "" {
			return fmt.Errorf("command_invocations[%d] needs a stdout_contract_ref or exit_code_contract_ref", i)
		}
	}
	return nil
}

func (s writeRequestedInvocation) channels() [2]struct{ channel, ref string } {
	return [2]struct{ channel, ref string }{{types.WriteCommandStdout, s.StdoutRef}, {types.WriteCommandExitCode, s.ExitCodeRef}}
}

// Include generated IDs in the collision check, but do not let a
// declaration point at an implicitly generated contract.
func writeInvocationContractIndex(contracts []types.WriteBehaviorContract) map[string][]int {
	byID := make(map[string][]int)
	for i, c := range contracts {
		id := strings.TrimSpace(c.ID)
		if id == "" {
			id = fmt.Sprintf("contract-%d", i+1)
		}
		byID[id] = append(byID[id], i)
	}
	return byID
}

// Report all affected channels in one retry, using only original wire
// addresses. Never echo proposal values or resolve duplicates by dropping
// operands. One string link to one explicitly named contract is legitimate.
func writeInvocationOwnershipRepair(specs []writeRequestedInvocation, contracts []types.WriteBehaviorContract, constraints []emitWriteAnalysisConstraint) *types.ToolRepair {
	if len(specs) == 0 {
		return nil
	}
	byID := writeInvocationContractIndex(contracts)
	type claim struct {
		field  string
		inline bool
	}
	claimed := map[string]claim{}
	var fields, problems []string
	omitted := 0
	add := func(left, right string) {
		if len(problems) >= 2*writeInvocationCountLimit {
			omitted++
			return
		}
		for _, path := range []string{left, right} {
			if !slices.Contains(fields, path) {
				fields = append(fields, path)
			}
		}
		problems = append(problems, left+" conflicts with "+right)
	}
	for i, s := range specs {
		for _, b := range s.channels() {
			if b.ref == "" {
				continue
			}
			field := fmt.Sprintf("command_invocations[%d].%s_contract_ref", i, b.channel)
			inline := s.inlineReports[b.channel]
			if inline {
				field += ".report_as"
			}
			if first, ok := claimed[b.ref]; ok {
				add(field, first.field)
				// A string reference can precede a conflicting inline
				// declaration. Include the explicit ID in that order too.
				if !inline || first.inline {
					continue
				}
			}
			claimed[b.ref] = claim{field, inline}
			owners := byID[b.ref]
			if !inline && len(owners) == 1 && contracts[owners[0]].ID == b.ref {
				continue
			}
			for _, index := range owners {
				add(field, fmt.Sprintf("behavior_contracts[%d].id", index))
			}
		}
	}
	if len(problems) == 0 {
		return nil
	}
	// A copied example target would immediately cause a second rejection.
	// Use the wire indices, not the compacted constraint roster.
	for i, c := range constraints {
		if strings.TrimSpace(c.Kind) == writeConstraintCommandLiteral && claimed[strings.TrimSpace(c.Target)].field == "" {
			if len(problems) >= 2*writeInvocationCountLimit {
				omitted++
				continue
			}
			field := fmt.Sprintf("constraints[%d].target", i)
			fields = append(fields, field)
			problems = append(problems, field+" must cite an actual channel ID for command_request_literal")
		}
	}
	if omitted != 0 {
		problems = append(problems, fmt.Sprintf("%d additional conflicts omitted", omitted))
	}
	return &types.ToolRepair{
		Code: "write_command_channel_conflict", Fields: fields,
		Hint: strings.Join(problems, "; ") + ". Use a distinct ID per channel. For report only keep report_as and remove only its duplicate report row. For a requested comparison keep the matching explicit contract, operator and expected bytes; replace the whole channel object with its string ID. If the ID belongs to another check or is implicit, use a fresh ID. Preserve caller checks separately from processes.",
	}
}

func bindWriteRequestedInvocations(contracts []types.WriteBehaviorContract, specs []writeRequestedInvocation) error {
	byID := writeInvocationContractIndex(contracts)
	for i, s := range specs {
		for _, binding := range s.channels() {
			if binding.ref == "" {
				continue
			}
			indices := byID[binding.ref]
			if len(indices) != 1 || contracts[indices[0]].ID != binding.ref {
				return fmt.Errorf("command_invocations[%d].%s_contract_ref must name one explicit, unique behavior contract", i, binding.channel)
			}
			c := &contracts[indices[0]]
			kind := types.WriteBehaviorContractKind(strings.ToLower(strings.TrimSpace(string(c.Kind))))
			if c.CommandObservation != nil || (kind != types.WriteBehaviorCommandResult && !(binding.channel == types.WriteCommandStdout && kind == types.WriteBehaviorStdout)) {
				return fmt.Errorf("command_invocations[%d].%s_contract_ref has an incompatible or already bound contract", i, binding.channel)
			}
			if strings.EqualFold(strings.TrimSpace(string(c.Polarity)), string(types.WriteBehaviorPolarityObserved)) {
				return fmt.Errorf("command_invocations[%d] declares a requested observation, not an already observed result", i)
			}
			c.CommandObservation = &types.WriteCommandObservation{Argv: append([]string(nil), s.Argv...), WorkingDir: s.WorkingDir, Channel: binding.channel}
		}
	}
	return nil
}

// WriteAnalysisRetryFields constructs both public fields together. The
// persisted shape omits empty operands; re-emission requires an explicit
// empty string on a command channel. Keep ordinary contracts byte-identical.
func WriteAnalysisRetryFields(contracts []types.WriteBehaviorContract, constraints ...types.WriteConstraint) ([]any, json.RawMessage, error) {
	unbound := slices.Clone(contracts)
	specs, err := UnbindWriteRequestedInvocationsForRetry(unbound, constraints...)
	if err != nil {
		return nil, nil, err
	}
	rows := make([]any, len(contracts))
	for i, c := range unbound {
		rows[i] = c
		if contracts[i].CommandObservation != nil && c.Expected == "" {
			rows[i] = struct {
				types.WriteBehaviorContract
				Expected string `json:"expected"`
			}{c, ""}
		}
	}
	return rows, specs, nil
}

// UnbindWriteRequestedInvocationsForRetry reverses the public emitter's
// projection on a caller-owned contract slice. An ordinary contract retains
// its original wire shape. A persisted but non-representable binding must
// never become a weaker declaration; nothing is changed on failure.
func UnbindWriteRequestedInvocationsForRetry(contracts []types.WriteBehaviorContract, constraints ...types.WriteConstraint) (json.RawMessage, error) {
	var specs []writeRequestedInvocation
	indices := make(map[string]int)
	unresolved := false
	for _, c := range contracts {
		o := c.CommandObservation
		if o == nil {
			continue
		}
		if c.ID == "" {
			return nil, fmt.Errorf("command observation has no contract reference")
		}
		if o.UnresolvedRequestQuote != "" {
			if !pendingCommandRepresentable(c, constraints) {
				return nil, fmt.Errorf("unrepresentable unresolved command request")
			}
			unresolved = true
			continue
		}
		key := o.SpecID() // length-delimited argv and cwd; not an execution identity
		i, ok := indices[key]
		if !ok {
			i = len(specs)
			indices[key] = i
			specs = append(specs, writeRequestedInvocation{WorkingDir: o.WorkingDir, Argv: slices.Clone(o.Argv)})
		}
		var ref *string
		switch o.Channel {
		case types.WriteCommandStdout:
			ref = &specs[i].StdoutRef
		case types.WriteCommandExitCode:
			ref = &specs[i].ExitCodeRef
		default:
			return nil, fmt.Errorf("unrepresentable requested command channel")
		}
		if *ref != "" {
			return nil, fmt.Errorf("multiple contracts for the same requested command channel")
		}
		*ref = c.ID
	}
	if len(specs) == 0 && !unresolved {
		return nil, nil
	}
	// Check the inverse through exactly the same argument/cwd, budget,
	// contract ID, kind and observation-authority rules as a new emission.
	check := slices.Clone(contracts)
	for i := range check {
		check[i].CommandObservation = nil
	}
	if err := validateWriteInvocationSpecs(specs, check); err != nil {
		return nil, err
	}
	if err := bindWriteRequestedInvocations(check, specs); err != nil {
		return nil, err
	}
	var wire json.RawMessage
	if len(specs) > 0 {
		var err error
		wire, err = json.Marshal(specs)
		if err != nil {
			return nil, err
		}
	}
	for i := range contracts {
		contracts[i].CommandObservation = nil
	}
	return wire, nil
}
