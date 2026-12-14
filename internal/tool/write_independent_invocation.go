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
}

const writeInvocationCountLimit = 12
const writeInvocationArgLimit = 64

func writeRequestedInvocationsSchema() map[string]any {
	return map[string]any{"type": "array", "maxItems": writeInvocationCountLimit, "x-codrax-exact-shape": true,
		"description": "For a separately requested command with known argument boundaries and working directory, declare it once. Use argv as a JSON array including the program (do not wrap it in a shell). Bind only the requested stdout and/or exit status to their distinct behavior contract IDs. For observation alone use required=true, polarity=expected, operator=satisfies, expected=\"\" (required string), description in subject. Use equals only for a required exact comparison; preserve stdout whitespace including any final newline. This is not authorization or execution; only a matching independent receipt could establish the outcome, not a suite or probe. When running existing tests, do not declare your chosen test runner here. For a separately named command, a command_request_literal constraint can cite an entire inline code span or standalone command line (target=one channel contract ID, note=the fragment). Only a same-fragment cd DIR && command also attests a literal directory mention. A mention is not permission. For a separate outcome with unclear argv/cwd use unresolved_command_request instead, target=its stdout or command_result contract ID, note=one exact current-request excerpt; do not guess argv.",
		"items": map[string]any{"type": "object", "additionalProperties": false, "required": []string{"argv", "working_dir"}, "anyOf": []map[string]any{{"required": []string{"stdout_contract_ref"}}, {"required": []string{"exit_code_contract_ref"}}},
			"properties": map[string]any{
				"argv":                   map[string]any{"type": "array", "minItems": 1, "maxItems": writeInvocationArgLimit, "items": map[string]any{"type": "string"}},
				"working_dir":            map[string]any{"type": "string", "description": "Canonical repository-relative directory; use . for its root."},
				"stdout_contract_ref":    map[string]any{"type": "string", "description": "ID of a stdout or command_result contract for this process's stdout."},
				"exit_code_contract_ref": map[string]any{"type": "string", "description": "ID of a command_result contract for this process's exit status."},
			}},
	}
}

func decodeWriteRequestedInvocations(raw json.RawMessage) ([]writeRequestedInvocation, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	// Go's native decoder maps null elements in []string to "". Test the
	// original type before assigning argv; an actual empty argument is valid.
	schema, _ := json.Marshal(writeRequestedInvocationsSchema())
	if err := toolparam.Validate(raw, schema); err != nil {
		return nil, fmt.Errorf("command_invocations: %w", err)
	}
	var specs []writeRequestedInvocation
	err := json.Unmarshal(raw, &specs)
	return specs, err
}

func bindWriteRequestedInvocations(contracts []types.WriteBehaviorContract, specs []writeRequestedInvocation) error {
	if len(specs) > writeInvocationCountLimit {
		return fmt.Errorf("command_invocations exceeds the %d-entry budget", writeInvocationCountLimit)
	}
	byID := make(map[string][]int)
	for i, c := range contracts {
		if c.CommandObservation != nil {
			return fmt.Errorf("behavior_contracts[%d].command_observation is producer-owned; use command_invocations", i)
		}
		// Include generated IDs in the collision check, but do not let a
		// declaration point at an implicitly generated contract.
		id := strings.TrimSpace(c.ID)
		if id == "" {
			id = fmt.Sprintf("contract-%d", i+1)
		}
		byID[id] = append(byID[id], i)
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
		for _, binding := range []struct{ channel, ref string }{{types.WriteCommandStdout, s.StdoutRef}, {types.WriteCommandExitCode, s.ExitCodeRef}} {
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
